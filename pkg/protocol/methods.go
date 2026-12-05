package protocol

// Canonical JSON-RPC 2.0 method and server notification names.
const (
	MethodDaemonPing    = "daemon.ping"
	MethodDaemonInfo    = "daemon.info"
	MethodAuthHandshake = "auth.handshake"
	MethodAuthPair      = "auth.pair"

	MethodProjectList   = "project.list"
	MethodProjectOpen   = "project.open"
	MethodProjectRemove = "project.remove"

	MethodWorktreeList       = "worktree.list"
	MethodWorktreeBranches   = "worktree.branches"
	MethodWorktreeFiles      = "worktree.files"
	MethodWorktreeCreate     = "worktree.create"
	MethodWorktreeDiff       = "worktree.diff"
	MethodWorktreeApplyHunk  = "worktree.apply_hunk"
	MethodWorktreeRevertHunk = "worktree.revert_hunk"
	MethodWorktreeMerge      = "worktree.merge"
	MethodWorktreeRemove     = "worktree.remove"

	MethodSessionList           = "session.list"
	MethodSessionCreate         = "session.create"
	MethodSessionGet            = "session.get"
	MethodSessionDigest         = "session.digest"
	MethodSessionRename         = "session.rename"
	MethodSessionArchive        = "session.archive"
	MethodSessionSetModel       = "session.set_model"
	MethodSessionSetAccessMode  = "session.set_access_mode"
	MethodSessionSetHarness     = "session.set_harness"
	MethodSessionMoveWorktree   = "session.move_worktree"
	MethodSessionHandoffPreview = "session.handoff_preview"
	MethodSessionCommands       = "session.commands"

	MethodHarnessRefreshModels = "harness.refresh_models"

	MethodMemoryList   = "memory.list"
	MethodMemoryUpsert = "memory.upsert"

	MethodTurnStart             = "turn.start"
	MethodTurnSteer             = "turn.steer"
	MethodTurnQueue             = "turn.queue"
	MethodTurnDequeue           = "turn.dequeue"
	MethodTurnCancel            = "turn.cancel"
	MethodTurnSubmitAnnotations = "turn.submit_annotations"

	MethodPlanUpdate = "plan.update"

	MethodApprovalList    = "approval.list"
	MethodApprovalRespond = "approval.respond"

	MethodEventsSubscribe = "events.subscribe"
	MethodEventsReplay    = "events.replay"

	MethodPTYOpen   = "pty.open"
	MethodPTYResize = "pty.resize"
	MethodPTYClose  = "pty.close"

	// Server-to-client push notifications
	NotifyEvent            = "events.push"
	NotifyPTYExit          = "pty.exit"
	NotifyHeartbeat        = "daemon.heartbeat"
	NotifyHarnessesUpdated = "harnesses.updated"
)

// SubscribeEventsParams subscribes the connection to canonical events with seq > AfterSeq.
type SubscribeEventsParams struct {
	AfterSeq   uint64   `json:"after_seq"`
	SessionIDs []string `json:"session_ids,omitempty"`
}

// ReplayEventsParams fetches historical canonical events in ascending Seq order.
type ReplayEventsParams struct {
	SessionID string `json:"session_id,omitempty"`
	AfterSeq  uint64 `json:"after_seq"`
	Limit     int    `json:"limit,omitempty"`
}

// ReplayEventsResult returns a page of events and whether additional pages remain.
type ReplayEventsResult struct {
	Events     []EventEnvelope `json:"events"`
	CurrentSeq uint64          `json:"current_seq"`
	HasMore    bool            `json:"has_more"`
}

// CreateSessionParams creates a new session bound to a project/worktree and harness.
// When CreateWorktree is true and WorktreeID is empty, skeind creates a new isolated
// Git worktree (auto-naming the branch skein/<hex> when WorktreeBranch is omitted).
type CreateSessionParams struct {
	ProjectID      string      `json:"project_id"`
	WorktreeID     string      `json:"worktree_id,omitempty"`
	CreateWorktree bool        `json:"create_worktree,omitempty"`
	WorktreeBranch string      `json:"worktree_branch,omitempty"`
	BaseBranch     string      `json:"base_branch,omitempty"`
	Title           string      `json:"title,omitempty"`
	Harness         HarnessKind `json:"harness"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	AccessMode      AccessMode  `json:"access_mode,omitempty"`
}

// SetSessionHarnessParams switches a thread's active harness in-place with portable
// context handoff (and delta handoff when returning to a previously used harness).
type SetSessionHarnessParams struct {
	SessionID       string      `json:"session_id"`
	Harness         HarnessKind `json:"harness"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
}

// MoveSessionWorktreeParams moves an idle session to an existing or newly created worktree.
type MoveSessionWorktreeParams struct {
	SessionID      string `json:"session_id"`
	WorktreeID     string `json:"worktree_id,omitempty"`
	CreateWorktree bool   `json:"create_worktree,omitempty"`
	Branch         string `json:"branch,omitempty"`
	BaseBranch     string `json:"base_branch,omitempty"`
}

// HandoffPreviewParams requests a budgeted portable context handoff preview for sessionID.
type HandoffPreviewParams struct {
	SessionID     string      `json:"session_id"`
	TargetHarness HarnessKind `json:"target_harness,omitempty"`
	AfterSeq      uint64      `json:"after_seq,omitempty"`
	TokenCap      int         `json:"token_cap,omitempty"`
}

// ListWorktreeFilesParams lists files within a project or worktree for @ file-mention autocomplete.
type ListWorktreeFilesParams struct {
	ProjectID  string `json:"project_id,omitempty"`
	WorktreeID string `json:"worktree_id,omitempty"`
	Query      string `json:"query,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

// ListWorktreeFilesResult returns normalized relative file paths matching a worktree.files query.
type ListWorktreeFilesResult struct {
	WorktreeID string   `json:"worktree_id,omitempty"`
	Files      []string `json:"files"`
	Truncated  bool     `json:"truncated,omitempty"`
}

// ListSessionCommandsParams fetches available slash commands and skills for a session.
type ListSessionCommandsParams struct {
	SessionID string `json:"session_id"`
}

// RefreshHarnessModelsParams requests a live model catalog refresh for one or all harnesses.
type RefreshHarnessModelsParams struct {
	Harness HarnessKind `json:"harness,omitempty"`
	Force   bool        `json:"force,omitempty"`
}

// HarnessesUpdatedPayload carries the updated harness descriptors pushed via NotifyHarnessesUpdated.
type HarnessesUpdatedPayload struct {
	Harnesses []HarnessInfo `json:"harnesses"`
}

// MemoryListParams lists user/agent structured memories for a project (excluding internal runtime keys).
type MemoryListParams struct {
	ProjectID string `json:"project_id"`
	SessionID string `json:"session_id,omitempty"`
	Scope     string `json:"scope,omitempty"`
}

// MemoryUpsertParams creates or updates a user/agent structured memory entry.
type MemoryUpsertParams struct {
	ProjectID string   `json:"project_id"`
	SessionID string   `json:"session_id,omitempty"`
	Scope     string   `json:"scope"`
	Key       string   `json:"key"`
	Content   string   `json:"content"`
	Tags      []string `json:"tags,omitempty"`
}

// StartTurnParams begins a new user turn in an existing session.
type StartTurnParams struct {
	SessionID   string              `json:"session_id"`
	Prompt      string              `json:"prompt"`
	Attachments []ContextAttachment `json:"attachments,omitempty"`
}

// SteerTurnParams injects mid-turn guidance into an active turn (requires Capabilities.CanSteer).
type SteerTurnParams struct {
	SessionID   string             `json:"session_id"`
	TurnID      string             `json:"turn_id,omitempty"`
	Instruction string             `json:"instruction"`
	Annotations []InlineAnnotation `json:"annotations,omitempty"`
}

// QueueTurnParams enqueues a follow-up prompt to execute automatically after the current turn completes.
type QueueTurnParams struct {
	SessionID   string              `json:"session_id"`
	Prompt      string              `json:"prompt"`
	Attachments []ContextAttachment `json:"attachments,omitempty"`
}

// QueueTurnResult confirms placement in the per-session FIFO prompt queue (Position == 0 when started immediately).
type QueueTurnResult struct {
	QueueID   string `json:"queue_id"`
	SessionID string `json:"session_id"`
	Position  int    `json:"position"`
}

// DequeueTurnParams removes a previously queued follow-up prompt before dispatch.
type DequeueTurnParams struct {
	SessionID string `json:"session_id"`
	QueueID   string `json:"queue_id"`
}

// UpdatePlanParams persists human-edited plan steps and optionally notifies the agent.
type UpdatePlanParams struct {
	SessionID   string     `json:"session_id"`
	Steps       []PlanStep `json:"steps"`
	SendToAgent bool       `json:"send_to_agent,omitempty"`
	Note        string     `json:"note,omitempty"`
}

// SubmitAnnotationsParams sends inline Diff review annotations back to the session agent.
type SubmitAnnotationsParams struct {
	SessionID   string             `json:"session_id"`
	Prompt      string             `json:"prompt,omitempty"`
	Annotations []InlineAnnotation `json:"annotations"`
}

// RespondApprovalParams resolves a pending ApprovalRequest.
type RespondApprovalParams struct {
	ApprovalID string           `json:"approval_id"`
	SessionID  string           `json:"session_id"`
	Decision   ApprovalDecision `json:"decision"`
	Note       string           `json:"note,omitempty"`
}

// PTYOpenParams opens an escape-hatch PTY session (shell, OAuth login, or external TUI tool).
type PTYOpenParams struct {
	ProjectID  string            `json:"project_id,omitempty"`
	WorktreeID string            `json:"worktree_id,omitempty"`
	Cwd        string            `json:"cwd,omitempty"`
	Command    string            `json:"command,omitempty"`
	Args       []string          `json:"args,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	Cols       uint16            `json:"cols"`
	Rows       uint16            `json:"rows"`
}

// PTYOpenResult returns the stream identifier for WebSocket binary PTY bridging.
type PTYOpenResult struct {
	PTYID  string `json:"pty_id"`
	WSPath string `json:"ws_path"`
}

// PTYResizeParams updates terminal dimensions on an active PTY session.
type PTYResizeParams struct {
	PTYID string `json:"pty_id"`
	Cols  uint16 `json:"cols"`
	Rows  uint16 `json:"rows"`
}
