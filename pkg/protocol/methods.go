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
	MethodWorktreeCreate     = "worktree.create"
	MethodWorktreeDiff       = "worktree.diff"
	MethodWorktreeApplyHunk  = "worktree.apply_hunk"
	MethodWorktreeRevertHunk = "worktree.revert_hunk"
	MethodWorktreeMerge      = "worktree.merge"
	MethodWorktreeRemove     = "worktree.remove"

	MethodSessionList          = "session.list"
	MethodSessionCreate        = "session.create"
	MethodSessionGet           = "session.get"
	MethodSessionDigest        = "session.digest"
	MethodSessionRename        = "session.rename"
	MethodSessionArchive       = "session.archive"
	MethodSessionFork          = "session.fork"
	MethodSessionHandoff       = "session.handoff"
	MethodSessionSetModel      = "session.set_model"
	MethodSessionSetAccessMode = "session.set_access_mode"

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
	NotifyEvent     = "events.push"
	NotifyPTYExit   = "pty.exit"
	NotifyHeartbeat = "daemon.heartbeat"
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
type CreateSessionParams struct {
	ProjectID  string      `json:"project_id"`
	WorktreeID string      `json:"worktree_id,omitempty"`
	Title      string      `json:"title,omitempty"`
	Harness    HarnessKind `json:"harness"`
	Model      string      `json:"model,omitempty"`
	AccessMode AccessMode  `json:"access_mode,omitempty"`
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

// SessionHandoffParams creates a new goal-directed child session with an editable summary prompt.
type SessionHandoffParams struct {
	SessionID     string `json:"session_id"`
	Goal          string `json:"goal,omitempty"`
	SummaryPrompt string `json:"summary_prompt,omitempty"`
	Title         string `json:"title,omitempty"`
	WorktreeID    string `json:"worktree_id,omitempty"`
}

// SessionHandoffResult returns the created child session and optional initial TurnID when SummaryPrompt is non-empty.
type SessionHandoffResult struct {
	Session Session `json:"session"`
	TurnID  string  `json:"turn_id,omitempty"`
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
