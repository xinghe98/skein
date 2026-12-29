package protocol

import "time"

// Canonical JSON-RPC 2.0 method and server notification names.
const (
	MethodDaemonPing            = "daemon.ping"
	MethodDaemonInfo            = "daemon.info"
	MethodDaemonOfficeToolchain = "daemon.office_toolchain"
	MethodAppUpdateCheck        = "app.update_check"
	MethodAppUpdateChunk        = "app.update_chunk"
	MethodAppUpdateRefresh      = "app.update_refresh"
	MethodAuthHandshake         = "auth.handshake"
	MethodAuthPair              = "auth.pair"

	MethodProjectList       = "project.list"
	MethodProjectOpen       = "project.open"
	MethodProjectRemove     = "project.remove"
	MethodProjectReorder    = "project.reorder"
	MethodProjectBrowseDirs = "project.browse_dirs"

	MethodWorkspaceArtifacts       = "workspace.artifacts"
	MethodWorkspaceReadFile        = "workspace.read_file"
	MethodWorkspacePreviewTable    = "workspace.preview_table"
	MethodWorkspaceStageAttachment = "workspace.stage_attachment"
	MethodWorkspaceBackups         = "workspace.backups"
	MethodWorkspaceRestoreBackup   = "workspace.restore_backup"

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
	MethodSessionSleep          = "session.sleep"
	MethodSessionSetState       = "session.set_state"
	MethodSessionDelete         = "session.delete"
	MethodSessionSetModel       = "session.set_model"
	MethodSessionSetAccessMode  = "session.set_access_mode"
	MethodSessionSetHarness     = "session.set_harness"
	MethodSessionMoveWorktree   = "session.move_worktree"
	MethodSessionHandoffPreview = "session.handoff_preview"
	MethodSessionCommands       = "session.commands"

	MethodHarnessRefreshModels = "harness.refresh_models"
	MethodHarnessUpgradeStatus = "harness.upgrade_status"
	MethodHarnessCheckUpdates  = "harness.check_updates"
	MethodHarnessUpgrade       = "harness.upgrade"
	MethodHarnessCancelUpgrade = "harness.cancel_upgrade"

	MethodRolesList = "roles.list"
	MethodRolesSet  = "roles.set"

	MethodUsageSummary = "usage.summary"
	MethodUsageQuotas  = "usage.quotas"

	MethodMemoryList   = "memory.list"
	MethodMemoryUpsert = "memory.upsert"
	MethodMemoryDelete = "memory.delete"

	MethodPeerList      = "peer.list"
	MethodPeerDigest    = "peer.digest"
	MethodPeerDiff      = "peer.diff"
	MethodPeerSend      = "peer.send"
	MethodPeerMessages  = "peer.messages"
	MethodPeerWait      = "peer.wait"
	MethodPeerWatch     = "peer.watch"
	MethodPeerClaim     = "peer.claim"
	MethodPeerHarnesses = "peer.harnesses"
	MethodPeerRoles     = "peer.roles"
	MethodPeerSpawn     = "peer.spawn"
	MethodPeerPolicyGet = "peer.policy_get"
	MethodPeerPolicySet = "peer.policy_set"

	MethodTurnStart             = "turn.start"
	MethodTurnSteer             = "turn.steer"
	MethodTurnQueue             = "turn.queue"
	MethodTurnDequeue           = "turn.dequeue"
	MethodTurnSend              = "turn.send"
	MethodTurnPromote           = "turn.promote"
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

	MethodPushRegister   = "push.register"
	MethodPushUnregister = "push.unregister"
	MethodPushStatus     = "push.status"

	// Server-to-client push notifications
	NotifyEvent                 = "events.push"
	NotifyPTYExit               = "pty.exit"
	NotifyHeartbeat             = "daemon.heartbeat"
	NotifyHarnessesUpdated      = "harnesses.updated"
	NotifyHarnessUpgradeUpdated = "harnesses.upgrade_updated"
	NotifyRolesUpdated          = "roles.updated"
	NotifyProjectUpdated        = "project.updated"
	NotifyProjectsReordered     = "projects.reordered"
	NotifyAppUpdateAvailable    = "app.update_available"
	NotifyUsageQuotasUpdated    = "usage.quotas_updated"
)

// SubscribeEventsParams subscribes the connection to canonical events with seq > AfterSeq.
type SubscribeEventsParams struct {
	AfterSeq   uint64   `json:"after_seq"`
	SessionIDs []string `json:"session_ids,omitempty"`
}

// ReplayEventsParams fetches historical canonical events in ascending Seq order.
type ReplayEventsParams struct {
	SessionID    string `json:"session_id,omitempty"`
	AfterSeq     uint64 `json:"after_seq"`
	Limit        int    `json:"limit,omitempty"`
	ExcludeDiffs bool   `json:"exclude_diffs,omitempty"`
}

// ReplayEventsResult returns a page of events and whether additional pages remain.
type ReplayEventsResult struct {
	Events     []EventEnvelope `json:"events"`
	CurrentSeq uint64          `json:"current_seq"`
	HasMore    bool            `json:"has_more"`
	// Compacted reports that this replay page was served directly from the daemon's
	// authoritative event store where cascading deletes (e.g. session/project removal)
	// may leave permanent historical sequence gaps rather than transient drops.
	Compacted bool `json:"compacted,omitempty"`
}

// CreateSessionParams creates a new session bound to a project/worktree and harness.
// When CreateWorktree is true and WorktreeID is empty, skeind creates a new isolated
// Git worktree (auto-naming the branch skein/<hex> when WorktreeBranch is omitted).
type CreateSessionParams struct {
	ProjectID       string      `json:"project_id"`
	WorktreeID      string      `json:"worktree_id,omitempty"`
	ParentSessionID string      `json:"parent_session_id,omitempty"`
	Role            string      `json:"role,omitempty"`
	Ephemeral       bool        `json:"ephemeral,omitempty"`
	CreateWorktree  bool        `json:"create_worktree,omitempty"`
	WorktreeBranch  string      `json:"worktree_branch,omitempty"`
	BaseBranch      string      `json:"base_branch,omitempty"`
	Title           string      `json:"title,omitempty"`
	Locale          string      `json:"locale,omitempty"`
	Harness         HarnessKind `json:"harness"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	AccessMode      AccessMode  `json:"access_mode,omitempty"`
}

// SetSessionStateParams updates per-session user preferences such as unread, muted, and pinned flags.
type SetSessionStateParams struct {
	SessionID string `json:"session_id"`
	Unread    *bool  `json:"unread,omitempty"`
	Muted     *bool  `json:"muted,omitempty"`
	Pinned    *bool  `json:"pinned,omitempty"`
}

// SessionSleepParams puts a session's active harness subprocess to sleep while keeping history.
type SessionSleepParams struct {
	SessionID string `json:"session_id"`
}

// SessionDeleteParams permanently deletes a session and its persisted history.
type SessionDeleteParams struct {
	SessionID string `json:"session_id"`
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

// ProjectUpdatedPayload carries an updated project record pushed via NotifyProjectUpdated
// (e.g. when lazy background project logo detection populates or refreshes a project's icon).
type ProjectUpdatedPayload struct {
	Project Project `json:"project"`
}

// ProjectReorderParams carries the desired manual ordering of project IDs on a host.
type ProjectReorderParams struct {
	ProjectIDs []string `json:"project_ids"`
}

// ProjectsReorderedPayload carries the authoritative ordered project records pushed via
// NotifyProjectsReordered after a manual project reorder completes on the host daemon.
type ProjectsReorderedPayload struct {
	HostID   string    `json:"host_id,omitempty"`
	Projects []Project `json:"projects"`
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
	SessionID   string              `json:"session_id"`
	TurnID      string              `json:"turn_id,omitempty"`
	Instruction string              `json:"instruction"`
	Attachments []ContextAttachment `json:"attachments,omitempty"`
	Annotations []InlineAnnotation  `json:"annotations,omitempty"`
}

// SendDeliveryMode controls how `turn.send` delivers a user message when the session
// already has an active or dispatching turn.
type SendDeliveryMode string

const (
	// SendDeliveryAuto starts immediately when idle; when running, steers if supported
	// (falling back cleanly to queue/start on race) or queues when non-steerable.
	SendDeliveryAuto SendDeliveryMode = "auto"
	// SendDeliverySteer starts immediately when idle; when running, steers if supported
	// and falls back to interrupt-and-send (cancel active turn + dispatch immediately next)
	// when the harness cannot inject mid-turn.
	SendDeliverySteer SendDeliveryMode = "steer"
	// SendDeliveryQueue starts immediately when idle; when running, appends to the FIFO queue.
	SendDeliveryQueue SendDeliveryMode = "queue"
	// SendDeliveryInterrupt starts immediately when idle; when running, cancels the active turn
	// and dispatches this message immediately next once the cancelled turn settles.
	SendDeliveryInterrupt SendDeliveryMode = "interrupt"
)

// SendTurnParams is the unified atomic turn-delivery RPC payload (`turn.send`).
// The daemon resolves the session's live turn state under lock so clients never
// fail due to stale running/idle races.
type SendTurnParams struct {
	SessionID   string              `json:"session_id"`
	Prompt      string              `json:"prompt"`
	Attachments []ContextAttachment `json:"attachments,omitempty"`
	Annotations []InlineAnnotation  `json:"annotations,omitempty"`
	Delivery    SendDeliveryMode    `json:"delivery,omitempty"`
	ClientMsgID string              `json:"client_msg_id,omitempty"`
}

// SendTurnResult describes how `turn.send` or `turn.promote` delivered the message.
type SendTurnResult struct {
	SessionID   string `json:"session_id"`
	Action      string `json:"action"` // "started" | "steered" | "queued" | "interrupt_queued"
	TurnID      string `json:"turn_id,omitempty"`
	QueueID     string `json:"queue_id,omitempty"`
	Position    int    `json:"position,omitempty"`
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

// PromoteQueuedTurnParams atomically promotes a queued follow-up turn to run now
// via mid-turn steer, immediate start (if idle), or interrupt-and-send.
type PromoteQueuedTurnParams struct {
	SessionID string `json:"session_id"`
	QueueID   string `json:"queue_id"`
	Interrupt bool   `json:"interrupt,omitempty"`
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
	Answers    []QuestionAnswer `json:"answers,omitempty"`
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

// PeerListParams lists sibling sessions, file overlaps, active claims, and policy for a project.
type PeerListParams struct {
	ProjectID       string `json:"project_id,omitempty"`
	CallerSessionID string `json:"caller_session_id,omitempty"`
	IncludeSelf     bool   `json:"include_self,omitempty"`
}

// PeerListResult returns live peer presence, detected overlaps, active claims, and policy.
type PeerListResult struct {
	ProjectID string         `json:"project_id,omitempty"`
	Peers     []PeerPresence `json:"peers"`
	Overlaps  []FileOverlap  `json:"overlaps,omitempty"`
	Claims    []PeerClaim    `json:"claims,omitempty"`
	Policy    PeerPolicy     `json:"policy"`
}

// PeerDigestParams requests a token-budgeted full or delta digest of a sibling session.
type PeerDigestParams struct {
	CallerSessionID string `json:"caller_session_id,omitempty"`
	TargetSessionID string `json:"target_session_id"`
	Mode            string `json:"mode,omitempty"` // "delta" | "full"
	AfterSeq        uint64 `json:"after_seq,omitempty"`
	TokenCap        int    `json:"token_cap,omitempty"`
}

// PeerDigestResult returns a bounded summary of a sibling session's progress and touched files.
type PeerDigestResult struct {
	SessionID       string        `json:"session_id"`
	ProjectID       string        `json:"project_id,omitempty"`
	Title           string        `json:"title,omitempty"`
	Harness         HarnessKind   `json:"harness,omitempty"`
	Branch          string        `json:"branch,omitempty"`
	Status          SessionStatus `json:"status"`
	Mode            string        `json:"mode"` // "delta" | "full"
	FromSeq         uint64        `json:"from_seq"`
	ToSeq           uint64        `json:"to_seq"`
	TokenCap        int           `json:"token_cap,omitempty"`
	EstimatedTokens int           `json:"estimated_tokens,omitempty"`
	Summary         string        `json:"summary,omitempty"`
	TouchedFiles    []string      `json:"touched_files,omitempty"`
	PlanSteps       []PlanStep    `json:"plan_steps,omitempty"`
	DigestText      string        `json:"digest_text,omitempty"`
	GeneratedAt     time.Time     `json:"generated_at"`
}

// PeerDiffParams requests the working tree unified diff for a sibling session.
type PeerDiffParams struct {
	CallerSessionID string `json:"caller_session_id,omitempty"`
	TargetSessionID string `json:"target_session_id"`
	MaxBytes        int    `json:"max_bytes,omitempty"`
}

// PeerDiffResult returns a sibling session's bounded unified patch and file statistics.
type PeerDiffResult struct {
	SessionID      string         `json:"session_id"`
	WorktreeID     string         `json:"worktree_id,omitempty"`
	Branch         string         `json:"branch,omitempty"`
	Patch          string         `json:"patch"`
	Files          []DiffFileStat `json:"files,omitempty"`
	TotalAdditions int            `json:"total_additions"`
	TotalDeletions int            `json:"total_deletions"`
	Truncated      bool           `json:"truncated,omitempty"`
}

// PeerSendParams sends a direct or project-broadcast peer message with optional wake/steer behavior.
type PeerSendParams struct {
	ProjectID     string          `json:"project_id,omitempty"`
	FromSessionID string          `json:"from_session_id,omitempty"`
	ToSessionID   string          `json:"to_session_id,omitempty"`
	Kind          PeerMessageKind `json:"kind,omitempty"`
	Body          string          `json:"body"`
	ReplyToID     string          `json:"reply_to_id,omitempty"`
	Artifacts     []string        `json:"artifacts,omitempty"`
	Wake          bool            `json:"wake,omitempty"`
	Steer         bool            `json:"steer,omitempty"`
	MarkRead      bool            `json:"mark_read,omitempty"`
}

// PeerSendResult reports the persisted peer message and resulting delivery action.
type PeerSendResult struct {
	Message    PeerMessage `json:"message"`
	Woke       bool        `json:"woke,omitempty"`
	Queued     bool        `json:"queued,omitempty"`
	Steered    bool        `json:"steered,omitempty"`
	ApprovalID string      `json:"approval_id,omitempty"`
}

// PeerMessagesParams queries persisted peer mailbox messages and optionally marks them read.
type PeerMessagesParams struct {
	ProjectID   string   `json:"project_id,omitempty"`
	SessionID   string   `json:"session_id,omitempty"`
	UnreadOnly  bool     `json:"unread_only,omitempty"`
	MarkRead    bool     `json:"mark_read,omitempty"`
	MessageIDs  []string `json:"message_ids,omitempty"`
	Limit       int      `json:"limit,omitempty"`
	IncludeSent bool     `json:"include_sent,omitempty"`
}

// PeerMessagesResult returns matched peer mailbox messages and remaining unread count.
type PeerMessagesResult struct {
	Messages    []PeerMessage `json:"messages"`
	UnreadCount int           `json:"unread_count,omitempty"`
}

// PeerWaitParams blocks until a sibling session matches a condition or receives a reply.
type PeerWaitParams struct {
	CallerSessionID string `json:"caller_session_id,omitempty"`
	TargetSessionID string `json:"target_session_id,omitempty"`
	ReplyToID       string `json:"reply_to_id,omitempty"`
	Until           string `json:"until,omitempty"` // "idle" | "reply" | "waiting_approval" | "turn_completed" | "any"
	TimeoutMS       int    `json:"timeout_ms,omitempty"`
}

// PeerWaitResult reports the outcome of a peer.wait call.
type PeerWaitResult struct {
	Matched      bool          `json:"matched"`
	TimedOut     bool          `json:"timed_out,omitempty"`
	Reason       string        `json:"reason,omitempty"`
	Presence     *PeerPresence `json:"presence,omitempty"`
	Reply        *PeerMessage  `json:"reply,omitempty"`
	FinalReply   string        `json:"final_reply,omitempty"`
	ChangedFiles []string      `json:"changed_files,omitempty"`
	DurationMs   int64         `json:"duration_ms,omitempty"`
	TokensPerSec float64       `json:"tokens_per_sec,omitempty"`
	TTFTMs       int64         `json:"ttft_ms,omitempty"`
	Usage        *TokenUsage   `json:"usage,omitempty"`
}

// PeerWatchParams registers (or cancels) a one-shot async daemon watcher that wakes
// CallerSessionID when TargetSessionID finishes its turn or delivers a matching reply.
type PeerWatchParams struct {
	CallerSessionID string `json:"caller_session_id,omitempty"`
	TargetSessionID string `json:"target_session_id,omitempty"`
	ReplyToID       string `json:"reply_to_id,omitempty"`
	Until           string `json:"until,omitempty"` // "idle" | "reply" | "waiting_approval" | "turn_completed" | "any"
	TimeoutMS       int    `json:"timeout_ms,omitempty"`
	Note            string `json:"note,omitempty"`
	Cancel          bool   `json:"cancel,omitempty"`
}

// PeerWatchResult reports an armed async watch, cancellation, or immediate match.
type PeerWatchResult struct {
	WatchID         string          `json:"watch_id,omitempty"`
	CallerSessionID string          `json:"caller_session_id,omitempty"`
	TargetSessionID string          `json:"target_session_id,omitempty"`
	ReplyToID       string          `json:"reply_to_id,omitempty"`
	Until           string          `json:"until,omitempty"`
	AlreadyMatched  bool            `json:"already_matched,omitempty"`
	Cancelled       bool            `json:"cancelled,omitempty"`
	CancelledCount  int             `json:"cancelled_count,omitempty"`
	ExpiresAt       *time.Time      `json:"expires_at,omitempty"`
	Wait            *PeerWaitResult `json:"wait,omitempty"`
}

// PeerClaimParams declares or releases advisory file/glob path claims for a session.
type PeerClaimParams struct {
	ProjectID string   `json:"project_id,omitempty"`
	SessionID string   `json:"session_id,omitempty"`
	Paths     []string `json:"paths,omitempty"`
	Note      string   `json:"note,omitempty"`
	Release   bool     `json:"release,omitempty"`
}

// PeerClaimResult returns active claims for the project and any resulting overlaps.
type PeerClaimResult struct {
	Claims   []PeerClaim   `json:"claims"`
	Overlaps []FileOverlap `json:"overlaps,omitempty"`
}

// PeerHarnessesParams requests the available harnesses, models, and effort tiers visible to a peer session.
type PeerHarnessesParams struct {
	ProjectID string      `json:"project_id,omitempty"`
	Harness   HarnessKind `json:"harness,omitempty"`
	Refresh   bool        `json:"refresh,omitempty"`
}

// PeerHarnessesResult returns available harness catalogs (with host binary paths scrubbed for peers).
type PeerHarnessesResult struct {
	Harnesses []HarnessInfo `json:"harnesses"`
}

// PeerSpawnParams asks skeind to spawn a managed child session within the caller's project
// with an explicit harness/model/effort or a configured model role.
type PeerSpawnParams struct {
	ProjectID       string      `json:"project_id,omitempty"`
	FromSessionID   string      `json:"from_session_id,omitempty"`
	Role            string      `json:"role,omitempty"`
	Harness         HarnessKind `json:"harness,omitempty"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	Title           string      `json:"title,omitempty"`
	Locale          string      `json:"locale,omitempty"`
	Prompt          string      `json:"prompt,omitempty"`
	Artifacts       []string    `json:"artifacts,omitempty"`
	WorktreeID      string      `json:"worktree_id,omitempty"`
	CreateWorktree  bool        `json:"create_worktree,omitempty"`
	WorktreeBranch  string      `json:"worktree_branch,omitempty"`
	BaseBranch      string      `json:"base_branch,omitempty"`
	AccessMode      AccessMode  `json:"access_mode,omitempty"`
	Ephemeral       *bool       `json:"ephemeral,omitempty"`
	LeafWorker      *bool       `json:"leaf_worker,omitempty"`
	NotifyParent    *bool       `json:"notify_parent,omitempty"`
}

// PeerSpawnResult describes the newly spawned managed child session and optional dispatch outcome.
type PeerSpawnResult struct {
	Session      Session      `json:"session"`
	Message      *PeerMessage `json:"message,omitempty"`
	Dispatched   bool         `json:"dispatched"`
	HopDepth     int          `json:"hop_depth"`
	DeliveredSeq uint64       `json:"delivered_seq,omitempty"`
}

// PeerPolicyGetParams fetches effective peer policy for a project (or host default when ProjectID is empty).
type PeerPolicyGetParams struct {
	ProjectID string `json:"project_id,omitempty"`
}

// PeerPolicyGetResult returns the effective peer policy and whether it was inherited from host defaults.
type PeerPolicyGetResult struct {
	ProjectID string     `json:"project_id,omitempty"`
	Policy    PeerPolicy `json:"policy"`
	Inherited bool       `json:"inherited,omitempty"`
}

// PeerPolicySetParams updates host-level (empty ProjectID) or project-level peer policy fields.
// Non-nil fields overwrite the current effective policy; nil fields are preserved.
type PeerPolicySetParams struct {
	ProjectID       string           `json:"project_id,omitempty"`
	Policy          *PeerPolicyMode  `json:"policy,omitempty"`
	Ambient         *PeerAmbientMode `json:"ambient,omitempty"`
	SteerOnConflict *bool            `json:"steer_on_conflict,omitempty"`
	MaxHopDepth     *int             `json:"max_hop_depth,omitempty"`
	TokenCap        *int             `json:"token_cap,omitempty"`
	WakeCooldownSec *int             `json:"wake_cooldown_sec,omitempty"`
}

// PeerPolicySetResult returns the updated effective peer policy.
type PeerPolicySetResult struct {
	ProjectID string     `json:"project_id,omitempty"`
	Policy    PeerPolicy `json:"policy"`
}

// MemoryDeleteParams deletes a persisted structured memory entry by scope and key.
type MemoryDeleteParams struct {
	ProjectID string `json:"project_id"`
	Scope     string `json:"scope"`
	Key       string `json:"key"`
}

// ArtifactInfo describes a workspace file deliverable or data artifact with preview/backup metadata.
type ArtifactInfo struct {
	Path           string    `json:"path"`
	Name           string    `json:"name"`
	Category       string    `json:"category"`
	MimeType       string    `json:"mime_type,omitempty"`
	SizeBytes      int64     `json:"size_bytes"`
	Binary         bool      `json:"binary,omitempty"`
	ModifiedAt     time.Time `json:"modified_at"`
	Status         string    `json:"status,omitempty"`
	HasBackup      bool      `json:"has_backup,omitempty"`
	LatestBackupID string    `json:"latest_backup_id,omitempty"`
	Previewable    bool      `json:"previewable,omitempty"`
}

// WorkspaceArtifactsParams lists and filters files/artifacts in a project or worktree.
type WorkspaceArtifactsParams struct {
	ProjectID  string `json:"project_id,omitempty"`
	WorktreeID string `json:"worktree_id,omitempty"`
	Query      string `json:"query,omitempty"`
	Category   string `json:"category,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

// WorkspaceArtifactsResult returns ranked workspace artifacts matching a query.
type WorkspaceArtifactsResult struct {
	ProjectID  string         `json:"project_id,omitempty"`
	WorktreeID string         `json:"worktree_id,omitempty"`
	RootPath   string         `json:"root_path,omitempty"`
	Artifacts  []ArtifactInfo `json:"artifacts"`
	Truncated  bool           `json:"truncated,omitempty"`
}

// WorkspaceReadFileParams reads a bounded byte chunk of a workspace file for preview or remote transfer.
type WorkspaceReadFileParams struct {
	ProjectID  string `json:"project_id,omitempty"`
	WorktreeID string `json:"worktree_id,omitempty"`
	Path       string `json:"path"`
	Offset     int64  `json:"offset,omitempty"`
	MaxBytes   int    `json:"max_bytes,omitempty"`
}

// WorkspaceReadFileResult returns base64-encoded file bytes and integrity metadata.
type WorkspaceReadFileResult struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	MimeType   string `json:"mime_type,omitempty"`
	SizeBytes  int64  `json:"size_bytes"`
	Offset     int64  `json:"offset"`
	BytesRead  int    `json:"bytes_read"`
	DataBase64 string `json:"data_base64"`
	EOF        bool   `json:"eof"`
	SHA256     string `json:"sha256,omitempty"`
}

// WorkspacePreviewTableParams requests a structured spreadsheet/table or document preview.
type WorkspacePreviewTableParams struct {
	ProjectID  string `json:"project_id,omitempty"`
	WorktreeID string `json:"worktree_id,omitempty"`
	Path       string `json:"path"`
	Sheet      string `json:"sheet,omitempty"`
	OffsetRow  int    `json:"offset_row,omitempty"`
	MaxRows    int    `json:"max_rows,omitempty"`
	MaxCols    int    `json:"max_cols,omitempty"`
}

// WorkspaceTablePreview carries a bounded table grid (XLSX/CSV/TSV) or text preview (DOCX/MD/TXT).
type WorkspaceTablePreview struct {
	Path        string     `json:"path"`
	Format      string     `json:"format"`
	Sheets      []string   `json:"sheets,omitempty"`
	ActiveSheet string     `json:"active_sheet,omitempty"`
	TotalRows   int        `json:"total_rows"`
	TotalCols   int        `json:"total_cols"`
	OffsetRow   int        `json:"offset_row,omitempty"`
	Headers     []string   `json:"headers,omitempty"`
	Rows        [][]string `json:"rows,omitempty"`
	TextPreview string     `json:"text_preview,omitempty"`
	Truncated   bool       `json:"truncated,omitempty"`
}

// WorkspaceStageAttachmentParams uploads a client file into the workspace staging inbox.
type WorkspaceStageAttachmentParams struct {
	ProjectID  string `json:"project_id,omitempty"`
	WorktreeID string `json:"worktree_id,omitempty"`
	FileName   string `json:"file_name"`
	MimeType   string `json:"mime_type,omitempty"`
	DataBase64 string `json:"data_base64"`
}

// WorkspaceStageAttachmentResult describes a file staged into the workspace inbox with its summary.
type WorkspaceStageAttachmentResult struct {
	Path         string `json:"path"`
	RelativePath string `json:"relative_path"`
	SizeBytes    int64  `json:"size_bytes"`
	MimeType     string `json:"mime_type,omitempty"`
	Category     string `json:"category"`
	Summary      string `json:"summary,omitempty"`
}

// WorkspaceBackupEntry describes a single automatic or manual snapshot of a workspace file.
type WorkspaceBackupEntry struct {
	ID           string    `json:"id"`
	OriginalPath string    `json:"original_path"`
	BackupPath   string    `json:"backup_path"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
	Reason       string    `json:"reason,omitempty"`
}

// WorkspaceBackupsParams queries available file backups in a workspace.
type WorkspaceBackupsParams struct {
	ProjectID  string `json:"project_id,omitempty"`
	WorktreeID string `json:"worktree_id,omitempty"`
	Path       string `json:"path,omitempty"`
}

// WorkspaceBackupsResult returns matching backup snapshots ordered newest first.
type WorkspaceBackupsResult struct {
	Backups []WorkspaceBackupEntry `json:"backups"`
}

// WorkspaceRestoreBackupParams restores a workspace file from a recorded backup snapshot.
type WorkspaceRestoreBackupParams struct {
	ProjectID  string `json:"project_id,omitempty"`
	WorktreeID string `json:"worktree_id,omitempty"`
	BackupID   string `json:"backup_id"`
}

// WorkspaceRestoreBackupResult confirms the restored workspace file path and backup ID.
type WorkspaceRestoreBackupResult struct {
	RestoredPath string `json:"restored_path"`
	BackupID     string `json:"backup_id"`
}

// OfficeToolStatus reports availability and version metadata for one document/office toolchain item.
type OfficeToolStatus struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Available   bool   `json:"available"`
	Version     string `json:"version,omitempty"`
	BinaryPath  string `json:"binary_path,omitempty"`
	InstallHint string `json:"install_hint,omitempty"`
}

// OfficeToolchainReport summarizes host Python and office document processing capabilities.
type OfficeToolchainReport struct {
	CheckedAt       time.Time          `json:"checked_at"`
	PythonAvailable bool               `json:"python_available"`
	PythonBinary    string             `json:"python_binary,omitempty"`
	PythonVersion   string             `json:"python_version,omitempty"`
	Tools           []OfficeToolStatus `json:"tools"`
}
