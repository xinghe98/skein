package protocol

import (
	"encoding/json"
	"time"
)

// EventType identifies a canonical event emitted by skeind's event-sourced store.
type EventType string

const (
	EventSessionCreated           EventType = "session.created"
	EventSessionUpdated           EventType = "session.updated"
	EventSessionBackgroundUpdated EventType = "session.background_updated"
	EventSessionDeleted           EventType = "session.deleted"
	EventTurnStarted       EventType = "turn.started"
	EventTurnSteered       EventType = "turn.steered"
	EventTurnQueued        EventType = "turn.queued"
	EventTurnCompleted     EventType = "turn.completed"
	EventMessageDelta      EventType = "message.delta"
	EventMessageCompleted  EventType = "message.completed"
	EventThoughtDelta      EventType = "thought.delta"
	EventWorkLogEntry      EventType = "worklog.entry"
	EventToolCallStarted   EventType = "tool.started"
	EventToolCallUpdated   EventType = "tool.updated"
	EventDiffUpdated       EventType = "diff.updated"
	EventPlanUpdated       EventType = "plan.updated"
	EventCommandsUpdated   EventType = "commands.updated"
	EventApprovalRequested   EventType = "approval.requested"
	EventApprovalResolved    EventType = "approval.resolved"
	EventSessionError        EventType = "session.error"
	EventPeerMessage         EventType = "peer.message"
	EventPeerPresenceUpdated EventType = "peer.presence_updated"
	EventPeerOverlapUpdated  EventType = "peer.overlap_updated"
	EventPeerPolicyUpdated   EventType = "peer.policy_updated"
)

// EventAdvancesSessionActivity reports whether typ represents a session lifecycle
// milestone that should advance Session.UpdatedAt (used for "Last updated" card
// sorting across desktop and mobile).
//
// High-frequency in-flight progress events (message/thought deltas, intermediate
// message completions, tool call updates, worklog entries, diff/plan/command
// refreshes, queue mutations, peer traffic, and metadata updates) return false so
// active session cards stay visually stable while streaming and shared-worktree
// diff fan-out never reshuffles unrelated sibling cards.
func EventAdvancesSessionActivity(typ EventType) bool {
	switch typ {
	case EventSessionCreated,
		EventTurnStarted,
		EventTurnSteered,
		EventTurnCompleted,
		EventApprovalRequested,
		EventSessionError:
		return true
	default:
		return false
	}
}

// EventEnvelope wraps every persisted and streamed canonical event.
// Seq is strictly monotonic across the daemon store to support gapless `after_seq` catch-up.
type EventEnvelope struct {
	Seq        uint64          `json:"seq"`
	SessionSeq uint64          `json:"session_seq"`
	SessionID  string          `json:"session_id"`
	TurnID     string          `json:"turn_id,omitempty"`
	Timestamp  time.Time       `json:"timestamp"`
	Type       EventType       `json:"type"`
	Payload    json.RawMessage `json:"payload"`
}

// NewEventEnvelope marshals payload into a canonical EventEnvelope.
func NewEventEnvelope(seq, sessionSeq uint64, sessionID, turnID string, ts time.Time, typ EventType, payload any) (*EventEnvelope, error) {
	raw, err := marshalOptional(payload)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	return &EventEnvelope{
		Seq:        seq,
		SessionSeq: sessionSeq,
		SessionID:  sessionID,
		TurnID:     turnID,
		Timestamp:  ts.UTC(),
		Type:       typ,
		Payload:    raw,
	}, nil
}

// MessageRole identifies the speaker in a timeline message.
type MessageRole string

const (
	RoleUser      MessageRole = "user"
	RoleAssistant MessageRole = "assistant"
	RoleSystem    MessageRole = "system"
)

// SessionBackgroundPayload is carried by the ephemeral live event
// EventSessionBackgroundUpdated to report adapter-watched background subagent
// wakeups, background tools/timers, or daemon peer watches active while a session waits.
type SessionBackgroundPayload struct {
	BackgroundSubagents  int                  `json:"background_subagents"`
	BackgroundTools      int                  `json:"background_tools"`
	BackgroundActivities []BackgroundActivity `json:"background_activities,omitempty"`
}

// TurnStartedPayload is carried by EventTurnStarted.
type TurnStartedPayload struct {
	TurnID      string              `json:"turn_id"`
	Prompt      string              `json:"prompt"`
	Attachments []ContextAttachment `json:"attachments,omitempty"`
	Harness     HarnessKind         `json:"harness,omitempty"`
}

// TurnSteeredPayload is carried by EventTurnSteered.
type TurnSteeredPayload struct {
	TurnID      string              `json:"turn_id"`
	Instruction string              `json:"instruction"`
	Attachments []ContextAttachment `json:"attachments,omitempty"`
	Annotations []InlineAnnotation  `json:"annotations,omitempty"`
}

// TurnQueuedPayload is carried by EventTurnQueued for per-session FIFO queue mutations.
type TurnQueuedPayload struct {
	QueueID     string              `json:"queue_id"`
	SessionID   string              `json:"session_id"`
	Prompt      string              `json:"prompt,omitempty"`
	Attachments []ContextAttachment `json:"attachments,omitempty"`
	Action      string              `json:"action"` // "queued" | "dequeued" | "promoted" | "dispatched"
	Position    int                 `json:"position,omitempty"`
	ClientMsgID string              `json:"client_msg_id,omitempty"`
	Interrupt   bool                `json:"interrupt,omitempty"`
}

// TokenUsage reports optional token, context window occupancy, and cost metrics at turn completion.
type TokenUsage struct {
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	ReasoningTokens  int64   `json:"reasoning_tokens,omitempty"`
	CachedTokens     int64   `json:"cached_tokens,omitempty"`
	CacheWriteTokens int64   `json:"cache_write_tokens,omitempty"`
	ContextTokens    int64   `json:"context_tokens,omitempty"`
	ContextWindow    int64   `json:"context_window,omitempty"`
	CostUSD          float64 `json:"cost_usd,omitempty"`
	CostSource       string  `json:"cost_source,omitempty"` // "reported" | "estimated" | "unknown"
}

// TurnCompletedPayload is carried by EventTurnCompleted.
type TurnCompletedPayload struct {
	TurnID     string      `json:"turn_id"`
	StopReason string      `json:"stop_reason"` // "end_turn" | "cancelled" | "max_tokens" | "error"
	DurationMs int64       `json:"duration_ms,omitempty"`
	Harness    HarnessKind `json:"harness,omitempty"`
	Model      string      `json:"model,omitempty"`
	Usage      *TokenUsage `json:"usage,omitempty"`
}

// MessageDeltaPayload is carried by EventMessageDelta.
type MessageDeltaPayload struct {
	MessageID string      `json:"message_id"`
	Role      MessageRole `json:"role"`
	Delta     string      `json:"delta"`
}

// MessageCompletedPayload is carried by EventMessageCompleted.
type MessageCompletedPayload struct {
	MessageID string      `json:"message_id"`
	Role      MessageRole `json:"role"`
	Content   string      `json:"content"`
}

// ThoughtDeltaPayload is carried by EventThoughtDelta.
type ThoughtDeltaPayload struct {
	ThoughtID  string `json:"thought_id"`
	Delta      string `json:"delta,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	Completed  bool   `json:"completed,omitempty"`
}

// WorkLogPayload represents a compact worklog item (edited files, search, command).
type WorkLogPayload struct {
	EntryID   string           `json:"entry_id"`
	TurnID    string           `json:"turn_id,omitempty"`
	Seq       uint64           `json:"seq,omitempty"`
	Kind      string           `json:"kind"` // "edit" | "read" | "search" | "command" | "subagent"
	Title     string           `json:"title"`
	Summary   string           `json:"summary,omitempty"`
	FilePaths []string         `json:"file_paths,omitempty"`
	Additions int              `json:"additions,omitempty"`
	Deletions int              `json:"deletions,omitempty"`
	Status    string           `json:"status"` // "running" | "done" | "failed"
	Subagent  *SubagentRunMeta `json:"subagent,omitempty"`
}

// FileLocation references a concrete file & optional line span touched by a tool.
type FileLocation struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
}

// ToolCallPayload is carried by EventToolCallStarted.
type ToolCallPayload struct {
	ToolCallID string          `json:"tool_call_id"`
	Name       string          `json:"name"`
	Kind       string          `json:"kind"` // "read" | "edit" | "execute" | "search" | "mcp" | "other"
	Input      json.RawMessage `json:"input,omitempty"`
	Locations  []FileLocation  `json:"locations,omitempty"`
	Status     string          `json:"status"` // "pending" | "running" | "done" | "failed"
}

// ToolCallUpdatePayload is carried by EventToolCallUpdated.
type ToolCallUpdatePayload struct {
	ToolCallID  string         `json:"tool_call_id"`
	Status      string         `json:"status"`
	OutputDelta string         `json:"output_delta,omitempty"`
	Locations   []FileLocation `json:"locations,omitempty"`
	Additions   int            `json:"additions,omitempty"`
	Deletions   int            `json:"deletions,omitempty"`
}

// DiffFileStat summarizes line or binary artifact changes in a single file within a worktree patch.
type DiffFileStat struct {
	Path       string     `json:"path"`
	OldPath    string     `json:"old_path,omitempty"`
	Status     string     `json:"status"` // "M" | "A" | "D" | "R"
	Additions  int        `json:"additions"`
	Deletions  int        `json:"deletions"`
	Binary     bool       `json:"binary,omitempty"`
	SizeBytes  int64      `json:"size_bytes,omitempty"`
	MimeType   string     `json:"mime_type,omitempty"`
	ModifiedAt *time.Time `json:"modified_at,omitempty"`
	Category   string     `json:"category,omitempty"` // "spreadsheet"|"document"|"presentation"|"pdf"|"image"|"data"|"code"|"other"
	BackupID   string     `json:"backup_id,omitempty"`
}

// DiffUpdatedPayload carries unified patch text ready for MyGo editor.ParsePatch / SetPatchFiles.
type DiffUpdatedPayload struct {
	WorktreeID     string         `json:"worktree_id"`
	Patch          string         `json:"patch"`
	Files          []DiffFileStat `json:"files,omitempty"`
	TotalAdditions int            `json:"total_additions"`
	TotalDeletions int            `json:"total_deletions"`
}

// PlanStep represents a structured step in the right-panel Plan tab.
type PlanStep struct {
	ID     string `json:"id,omitempty"`
	Title  string `json:"title"`
	Status string `json:"status"` // "pending" | "in_progress" | "done" | "skipped" | "failed"
}

// PlanUpdatedPayload is carried by EventPlanUpdated.
type PlanUpdatedPayload struct {
	Steps []PlanStep `json:"steps"`
}

// CommandsUpdatedPayload is carried by EventCommandsUpdated.
type CommandsUpdatedPayload struct {
	Commands []SlashCommand `json:"commands"`
}

// SessionDeletedPayload is carried by EventSessionDeleted when a session is permanently removed.
type SessionDeletedPayload struct {
	SessionID string `json:"session_id"`
}

// ApprovalKind categorizes permission gates requested by a harness.
type ApprovalKind string

const (
	ApprovalCommand     ApprovalKind = "command"
	ApprovalFileEdit    ApprovalKind = "file_edit"
	ApprovalNetwork     ApprovalKind = "network"
	ApprovalExternalMCP ApprovalKind = "mcp"
	ApprovalQuestion    ApprovalKind = "question"
)

// ApprovalBoundary categorizes the risk boundary crossed by a tool permission request.
type ApprovalBoundary string

const (
	BoundaryWorkspaceWrite   ApprovalBoundary = "workspace_write"
	BoundaryOutsideWorkspace ApprovalBoundary = "outside_workspace"
	BoundaryNetwork          ApprovalBoundary = "network"
	BoundarySecrets          ApprovalBoundary = "secrets"
	BoundaryDestructiveGit   ApprovalBoundary = "destructive_git"
	BoundaryCommand          ApprovalBoundary = "command"
	BoundaryQuestion         ApprovalBoundary = "question"
)

// ApprovalDecision represents the user's response to an ApprovalRequest.
type ApprovalDecision string

const (
	DecisionApproveOnce    ApprovalDecision = "approve_once"    // [y]
	DecisionApproveSession ApprovalDecision = "approve_session" // [a]
	DecisionDeny           ApprovalDecision = "deny"            // [d]
	DecisionAnswer         ApprovalDecision = "answer"          // interactive question submission
)

// QuestionOption is a single selectable choice within a structured QuestionPrompt.
type QuestionOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// QuestionPrompt describes one interactive question asked by a harness (ACP elicitation,
// Codex requestUserInput / MCP elicitation, or OMP interactive dialogs).
type QuestionPrompt struct {
	ID           string           `json:"id"`
	Header       string           `json:"header,omitempty"`
	Question     string           `json:"question"`
	MultiSelect  bool             `json:"multi_select,omitempty"`
	Options      []QuestionOption `json:"options,omitempty"`
	AllowOther   bool             `json:"allow_other,omitempty"`
	Skippable    bool             `json:"skippable,omitempty"`
	Multiline    bool             `json:"multiline,omitempty"`
	InitialValue string           `json:"initial_value,omitempty"`
	Placeholder  string           `json:"placeholder,omitempty"`
	IsSecret     bool             `json:"is_secret,omitempty"`
}

// QuestionAnswer records the user's selection(s) and/or free-text reply for one QuestionPrompt.
type QuestionAnswer struct {
	QuestionID string   `json:"question_id"`
	OptionIDs  []string `json:"option_ids,omitempty"`
	Other      string   `json:"other,omitempty"`
}

// ApprovalRequest is carried by EventApprovalRequested and surfaced in Global Approval Queue.
type ApprovalRequest struct {
	ApprovalID   string             `json:"approval_id"`
	SessionID    string             `json:"session_id"`
	TurnID       string             `json:"turn_id,omitempty"`
	ToolCallID   string             `json:"tool_call_id,omitempty"`
	Kind         ApprovalKind       `json:"kind"`
	Boundary     ApprovalBoundary   `json:"boundary,omitempty"`
	AutoApproved bool               `json:"auto_approved,omitempty"`
	Title        string             `json:"title,omitempty"`
	Message      string             `json:"message,omitempty"`
	Command      string             `json:"command,omitempty"`
	Cwd          string             `json:"cwd,omitempty"`
	FilePath     string             `json:"file_path,omitempty"`
	FilePaths    []string           `json:"file_paths,omitempty"`
	Patch        string             `json:"patch,omitempty"`
	ReasonCode   string             `json:"reason_code,omitempty"`
	Questions    []QuestionPrompt   `json:"questions,omitempty"`
	Options      []ApprovalDecision `json:"options"`
	CreatedAt    time.Time          `json:"created_at"`
}

// ApprovalResolution is carried by EventApprovalResolved.
type ApprovalResolution struct {
	ApprovalID string           `json:"approval_id"`
	SessionID  string           `json:"session_id"`
	Decision   ApprovalDecision `json:"decision"`
	Note       string           `json:"note,omitempty"`
	Answers    []QuestionAnswer `json:"answers,omitempty"`
	ResolvedAt time.Time        `json:"resolved_at"`
}

// SessionErrorPayload is carried by EventSessionError.
type SessionErrorPayload struct {
	Error       RPCError `json:"error"`
	Recoverable bool     `json:"recoverable"`
}

// PeerMessagePayload is carried by EventPeerMessage.
type PeerMessagePayload struct {
	Message PeerMessage `json:"message"`
}

// PeerPresenceUpdatedPayload is carried by EventPeerPresenceUpdated.
type PeerPresenceUpdatedPayload struct {
	ProjectID string         `json:"project_id"`
	Peers     []PeerPresence `json:"peers"`
	Claims    []PeerClaim    `json:"claims,omitempty"`
}

// PeerOverlapUpdatedPayload is carried by EventPeerOverlapUpdated.
type PeerOverlapUpdatedPayload struct {
	ProjectID string        `json:"project_id"`
	Overlaps  []FileOverlap `json:"overlaps"`
}

// PeerPolicyUpdatedPayload is carried by EventPeerPolicyUpdated.
type PeerPolicyUpdatedPayload struct {
	ProjectID string     `json:"project_id,omitempty"`
	Policy    PeerPolicy `json:"policy"`
}
