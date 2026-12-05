package protocol

import "time"

// TransportMode identifies how the client connects to a skeind host.
type TransportMode string

const (
	TransportLocal TransportMode = "local"
	TransportSSH   TransportMode = "ssh"
	TransportWSS   TransportMode = "wss"
	TransportRelay TransportMode = "relay"
)

// Valid reports whether m is a supported TransportMode.
func (m TransportMode) Valid() bool {
	switch m {
	case TransportLocal, TransportSSH, TransportWSS, TransportRelay:
		return true
	default:
		return false
	}
}

// HostInfo describes a local or remote skeind endpoint managed by the client.
type HostInfo struct {
	ID                    string        `json:"id"`
	Name                  string        `json:"name"`
	Mode                  TransportMode `json:"mode"`
	Address               string        `json:"address"`
	RelayURL              string        `json:"relay_url,omitempty"`
	RelayRouteID          string        `json:"relay_route_id,omitempty"`
	CertFingerprintSHA256 string        `json:"cert_fingerprint_sha256,omitempty"`
	HostPublicKeyX25519   string        `json:"host_public_key_x25519,omitempty"`
	Connected             bool          `json:"connected"`
	DaemonVersion         string        `json:"daemon_version,omitempty"`
	ZeroTelemetry         bool          `json:"zero_telemetry"`
}

// Project represents a workspace/repository tracked on a skeind host.
type Project struct {
	ID            string    `json:"id"`
	HostID        string    `json:"host_id"`
	Name          string    `json:"name"`
	RootPath      string    `json:"root_path"`
	DefaultBranch string    `json:"default_branch"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// WorktreeInfo represents a Git worktree managed for isolated parallel sessions.
type WorktreeInfo struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	Branch       string    `json:"branch"`
	BaseBranch   string    `json:"base_branch,omitempty"`
	HeadCommit   string    `json:"head_commit,omitempty"`
	Additions    int       `json:"additions"`
	Deletions    int       `json:"deletions"`
	ChangedFiles int       `json:"changed_files"`
	IsMain       bool      `json:"is_main"`
	Dirty        bool      `json:"dirty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// BranchRef describes a Git branch in a project repository and any worktree checking it out.
type BranchRef struct {
	Name         string `json:"name"`
	Current      bool   `json:"current"`
	IsDefault    bool   `json:"is_default,omitempty"`
	WorktreeID   string `json:"worktree_id,omitempty"`
	WorktreePath string `json:"worktree_path,omitempty"`
}

// SessionStatus represents the lifecycle state of an orchestrated thread/session.
type SessionStatus string

const (
	SessionIdle            SessionStatus = "idle"
	SessionRunning         SessionStatus = "running"
	SessionWaitingApproval SessionStatus = "waiting_approval"
	SessionError           SessionStatus = "error"
	SessionStopped         SessionStatus = "stopped"
)

// AccessMode controls tool execution autonomy requested for a session.
type AccessMode string

const (
	AccessAsk      AccessMode = "ask"
	AccessAutoEdit AccessMode = "auto_edit"
	AccessFullAuto AccessMode = "full_auto"
	AccessPlan     AccessMode = "plan"
)

// SessionSourceContext snapshots the Git checkout identity observed when a session
// was created so later branch switches on a shared checkout do not silently rewrite
// historical conversation branch identity.
type SessionSourceContext struct {
	RepoRoot     string    `json:"repo_root,omitempty"`
	WorktreePath string    `json:"worktree_path,omitempty"`
	Branch       string    `json:"branch,omitempty"`
	HeadSHA      string    `json:"head_sha,omitempty"`
	CapturedAt   time.Time `json:"captured_at,omitempty"`
}

// Session represents an agent conversation thread bound to a project/worktree.
type Session struct {
	ID              string                `json:"id"`
	ProjectID       string                `json:"project_id"`
	WorktreeID      string                `json:"worktree_id"`
	HostID          string                `json:"host_id"`
	Title           string                `json:"title"`
	Harness         HarnessKind           `json:"harness"`
	Model           string                `json:"model,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
	AccessMode      AccessMode            `json:"access_mode"`
	Status          SessionStatus         `json:"status"`
	Capabilities    Capabilities          `json:"capabilities"`
	SourceContext   *SessionSourceContext `json:"source_context,omitempty"`
	LastSeq         uint64                `json:"last_seq"`
	UnreadApprovals int                   `json:"unread_approvals"`
	Additions       int                   `json:"additions"`
	Deletions       int                   `json:"deletions"`
	CreatedAt       time.Time             `json:"created_at"`
	UpdatedAt       time.Time             `json:"updated_at"`
}

// SessionDigest is a compact state snapshot used for sidebar badges, fast reconnect,
// and Phase 2 mobile companion views without replaying full transcripts.
type SessionDigest struct {
	SessionID       string           `json:"session_id"`
	LastSeq         uint64           `json:"last_seq"`
	Status          SessionStatus    `json:"status"`
	Title           string           `json:"title"`
	Summary         string           `json:"summary,omitempty"`
	ActiveTool      string           `json:"active_tool,omitempty"`
	PendingApproval *ApprovalRequest `json:"pending_approval,omitempty"`
	Additions       int              `json:"additions"`
	Deletions       int              `json:"deletions"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

// ContextAttachment represents an @file, symbol, diff snippet, or portable handoff attached to a turn.
type ContextAttachment struct {
	Kind      string `json:"kind"` // "file" | "range" | "diff_annotation" | "handoff"
	Path      string `json:"path,omitempty"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
	Content   string `json:"content,omitempty"`
}

// ContextHandoffPacket is a token-budgeted portable context summary produced when
// switching harnesses in-place or migrating a session across worktrees.
type ContextHandoffPacket struct {
	SourceSessionID string      `json:"source_session_id"`
	SourceHarness   HarnessKind `json:"source_harness,omitempty"`
	TargetHarness   HarnessKind `json:"target_harness,omitempty"`
	Mode            string      `json:"mode"` // "full" | "delta"
	FromSeq         uint64      `json:"from_seq"`
	ToSeq           uint64      `json:"to_seq"`
	TokenCap        int         `json:"token_cap"`
	EstimatedTokens int         `json:"estimated_tokens"`
	IncludedItems   int         `json:"included_items"`
	OmittedItems    int         `json:"omitted_items"`
	OriginalRequest string      `json:"original_request,omitempty"`
	ChangedFiles    []string    `json:"changed_files,omitempty"`
	PlanSteps       []PlanStep  `json:"plan_steps,omitempty"`
	PromptText      string      `json:"prompt_text"`
	GeneratedAt     time.Time   `json:"generated_at"`
}

// MemoryRecord represents a backend-persisted structured memory record exposed over RPC.
type MemoryRecord struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	SessionID string    `json:"session_id,omitempty"`
	Scope     string    `json:"scope"`
	Key       string    `json:"key"`
	Content   string    `json:"content"`
	Tags      []string  `json:"tags,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// InlineAnnotation represents a user review note anchored to a Diff line/hunk
// that can be sent back into the active agent session.
type InlineAnnotation struct {
	ID        string    `json:"id"`
	FilePath  string    `json:"file_path"`
	Side      string    `json:"side"` // "old" | "new"
	Line      int       `json:"line"`
	HunkIndex int       `json:"hunk_index,omitempty"`
	Comment   string    `json:"comment"`
	CreatedAt time.Time `json:"created_at"`
}

// SlashCommand describes an agent-native slash command or workspace skill.
type SlashCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	InputHint   string `json:"input_hint,omitempty"`
	Source      string `json:"source,omitempty"` // "agent" | "skill" | "builtin"
}
