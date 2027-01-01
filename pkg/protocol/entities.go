package protocol

import (
	"sort"
	"strings"
	"time"
)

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
	AddressCandidates     []string      `json:"address_candidates,omitempty"`
	RelayURL              string        `json:"relay_url,omitempty"`
	RelayRouteID          string        `json:"relay_route_id,omitempty"`
	CertFingerprintSHA256 string        `json:"cert_fingerprint_sha256,omitempty"`
	HostPublicKeyX25519   string        `json:"host_public_key_x25519,omitempty"`
	Connected             bool          `json:"connected"`
	DaemonVersion         string        `json:"daemon_version,omitempty"`
	ZeroTelemetry         bool          `json:"zero_telemetry"`
}

// WorkspaceKind identifies whether a project root is backed by a Git repository
// or a plain local folder without Git metadata.
type WorkspaceKind string

const (
	WorkspaceKindGit    WorkspaceKind = "git"
	WorkspaceKindFolder WorkspaceKind = "folder"
)

// Valid reports whether k is a supported WorkspaceKind.
func (k WorkspaceKind) Valid() bool {
	switch k {
	case WorkspaceKindGit, WorkspaceKindFolder:
		return true
	default:
		return false
	}
}

// Project represents a workspace/repository tracked on a skeind host.
type Project struct {
	ID            string        `json:"id"`
	HostID        string        `json:"host_id"`
	Name          string        `json:"name"`
	RootPath      string        `json:"root_path"`
	DefaultBranch string        `json:"default_branch"`
	WorkspaceKind WorkspaceKind `json:"workspace_kind,omitempty"`
	IconPNGBase64 string        `json:"icon_png_base64,omitempty"`
	IconHash      string        `json:"icon_hash,omitempty"`
	IconSource    string        `json:"icon_source,omitempty"`
	SortOrder     int           `json:"sort_order,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

// IsGit reports whether the project uses Git repository tracking.
// An empty WorkspaceKind defaults to Git for backward compatibility.
func (p Project) IsGit() bool {
	return p.WorkspaceKind == "" || p.WorkspaceKind == WorkspaceKindGit
}

// EffectiveWorkspaceKind returns WorkspaceKindFolder for plain folders,
// and WorkspaceKindGit otherwise.
func (p Project) EffectiveWorkspaceKind() WorkspaceKind {
	if p.WorkspaceKind == WorkspaceKindFolder {
		return WorkspaceKindFolder
	}
	return WorkspaceKindGit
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

// IsWorking reports whether s represents an actively executing ("working") session
// eligible for live peer collaboration and overlap coordination. Non-working sessions
// (idle, waiting_approval, error, stopped) are strictly read-only for peers.
func (s SessionStatus) IsWorking() bool {
	return s == SessionRunning
}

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
	ParentSessionID string                `json:"parent_session_id,omitempty"`
	Role            string                `json:"role,omitempty"`
	Ephemeral       bool                  `json:"ephemeral,omitempty"`
	Title           string                `json:"title"`
	Harness         HarnessKind           `json:"harness"`
	LastTurnHarness HarnessKind           `json:"last_turn_harness,omitempty"`
	UsedHarnesses   []HarnessKind         `json:"used_harnesses,omitempty"`
	Model           string                `json:"model,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
	AccessMode      AccessMode            `json:"access_mode"`
	Status          SessionStatus         `json:"status"`
	Capabilities    Capabilities          `json:"capabilities"`
	SourceContext   *SessionSourceContext `json:"source_context,omitempty"`
	LastSeq         uint64                `json:"last_seq"`
	UnreadApprovals int                   `json:"unread_approvals"`
	Unread          bool                  `json:"unread,omitempty"`
	Muted           bool                  `json:"muted,omitempty"`
	Pinned          bool                  `json:"pinned,omitempty"`
	Archived            bool                  `json:"archived,omitempty"`
	Additions            int                  `json:"additions"`
	Deletions            int                  `json:"deletions"`
	BackgroundSubagents  int                  `json:"background_subagents,omitempty"`
	BackgroundTools      int                  `json:"background_tools,omitempty"`
	BackgroundActivities []BackgroundActivity `json:"background_activities,omitempty"`
	CreatedAt            time.Time            `json:"created_at"`
	UpdatedAt            time.Time            `json:"updated_at"`
	LastCompletedAt      *time.Time           `json:"last_completed_at,omitempty"`
}

// BackgroundActivityKind classifies a runtime background wait item attached to
// an idle session (post-end_turn command/timer/subagent/swarm or daemon peer watch).
type BackgroundActivityKind string

const (
	BackgroundActivityCommand   BackgroundActivityKind = "command"
	BackgroundActivitySubagent  BackgroundActivityKind = "subagent"
	BackgroundActivityTimer     BackgroundActivityKind = "timer"
	BackgroundActivityPeerWatch BackgroundActivityKind = "peer_watch"
	BackgroundActivitySwarm     BackgroundActivityKind = "swarm"
)

// MaxBackgroundActivities bounds serialized background activity entries per session
// to protect snapshot memory and mobile rendering budgets.
const MaxBackgroundActivities = 64

// BackgroundActivity describes one active background command, timer, subagent,
// swarm worker, or daemon peer watch keeping a session waiting asynchronously.
type BackgroundActivity struct {
	ID             string                 `json:"id"`
	Kind           BackgroundActivityKind `json:"kind"`
	Title          string                 `json:"title,omitempty"`
	SourceToolID   string                 `json:"source_tool_id,omitempty"`
	ChildSessionID string                 `json:"child_session_id,omitempty"`
	StartedAtMs    int64                  `json:"started_at_ms,omitempty"`
	TimeoutAtMs    int64                  `json:"timeout_at_ms,omitempty"`
}

// IsSubagentKind reports whether k represents a subagent or swarm collaborator wait.
func (k BackgroundActivityKind) IsSubagentKind() bool {
	return k == BackgroundActivitySubagent || k == BackgroundActivitySwarm
}

// NormalizeBackgroundActivities deduplicates, validates, deterministically sorts,
// and bounds a slice of background activity entries.
func NormalizeBackgroundActivities(in []BackgroundActivity) []BackgroundActivity {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]BackgroundActivity, len(in))
	for _, it := range in {
		id := strings.TrimSpace(it.ID)
		if id == "" {
			continue
		}
		kind := BackgroundActivityKind(strings.ToLower(strings.TrimSpace(string(it.Kind))))
		switch kind {
		case BackgroundActivityCommand, BackgroundActivitySubagent, BackgroundActivityTimer,
			BackgroundActivityPeerWatch, BackgroundActivitySwarm:
		default:
			kind = BackgroundActivityCommand
		}
		norm := BackgroundActivity{
			ID:             id,
			Kind:           kind,
			Title:          strings.TrimSpace(it.Title),
			SourceToolID:   strings.TrimSpace(it.SourceToolID),
			ChildSessionID: strings.TrimSpace(it.ChildSessionID),
			StartedAtMs:    max(int64(0), it.StartedAtMs),
			TimeoutAtMs:    max(int64(0), it.TimeoutAtMs),
		}
		if prev, exists := seen[id]; exists {
			if norm.Title == "" {
				norm.Title = prev.Title
			}
			if norm.SourceToolID == "" {
				norm.SourceToolID = prev.SourceToolID
			}
			if norm.ChildSessionID == "" {
				norm.ChildSessionID = prev.ChildSessionID
			}
			if norm.StartedAtMs == 0 || (prev.StartedAtMs > 0 && prev.StartedAtMs < norm.StartedAtMs) {
				norm.StartedAtMs = prev.StartedAtMs
			}
			if norm.TimeoutAtMs == 0 {
				norm.TimeoutAtMs = prev.TimeoutAtMs
			}
		}
		seen[id] = norm
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]BackgroundActivity, 0, len(seen))
	for _, it := range seen {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.StartedAtMs != b.StartedAtMs {
			if a.StartedAtMs == 0 {
				return false
			}
			if b.StartedAtMs == 0 {
				return true
			}
			return a.StartedAtMs < b.StartedAtMs
		}
		return a.ID < b.ID
	})
	if len(out) > MaxBackgroundActivities {
		out = out[:MaxBackgroundActivities]
	}
	return out
}

// SummarizeBackgroundActivities counts subagent/swarm vs tool/timer/peer_watch entries.
func SummarizeBackgroundActivities(items []BackgroundActivity) (subagents, tools int) {
	for _, it := range items {
		if it.Kind.IsSubagentKind() {
			subagents++
		} else {
			tools++
		}
	}
	return subagents, tools
}

// EqualBackgroundActivities reports whether two normalized or raw activity slices match.
func EqualBackgroundActivities(a, b []BackgroundActivity) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// HasBackgroundActivity reports whether the session currently has active
// background subagent wakeups, background tools, timers, or daemon peer watches.
func (s Session) HasBackgroundActivity() bool {
	return len(s.BackgroundActivities) > 0 || s.BackgroundSubagents > 0 || s.BackgroundTools > 0
}

// SessionDigest is a compact state snapshot used for sidebar badges, fast reconnect,
// and Phase 2 mobile companion views without replaying full transcripts.
type SessionDigest struct {
	SessionID            string               `json:"session_id"`
	LastSeq              uint64               `json:"last_seq"`
	Status               SessionStatus        `json:"status"`
	Title                string               `json:"title"`
	Role                 string               `json:"role,omitempty"`
	Ephemeral            bool                 `json:"ephemeral,omitempty"`
	LastTurnHarness      HarnessKind          `json:"last_turn_harness,omitempty"`
	UsedHarnesses        []HarnessKind        `json:"used_harnesses,omitempty"`
	Summary              string               `json:"summary,omitempty"`
	ActiveTool           string               `json:"active_tool,omitempty"`
	PendingApproval      *ApprovalRequest     `json:"pending_approval,omitempty"`
	Additions            int                  `json:"additions"`
	Deletions            int                  `json:"deletions"`
	OverlapCount         int                  `json:"overlap_count,omitempty"`
	UnreadPeerCount      int                  `json:"unread_peer_count,omitempty"`
	BackgroundSubagents  int                  `json:"background_subagents,omitempty"`
	BackgroundTools      int                  `json:"background_tools,omitempty"`
	BackgroundActivities []BackgroundActivity `json:"background_activities,omitempty"`
	UpdatedAt            time.Time            `json:"updated_at"`
	LastCompletedAt      *time.Time           `json:"last_completed_at,omitempty"`
}

// ContextAttachment kind constants.
const (
	ContextAttachmentFile           = "file"
	ContextAttachmentSession        = "session"
	ContextAttachmentRole           = "role"
	ContextAttachmentRange          = "range"
	ContextAttachmentDiffAnnotation = "diff_annotation"
	ContextAttachmentHandoff        = "handoff"
)

// ContextAttachment represents an @file, @session, @role, symbol, diff snippet, or portable handoff attached to a turn.
// For Kind == ContextAttachmentSession ("session"), Path holds the target sibling session ID and
// Content carries a clean display title on the wire/timeline; the daemon hydrates rich
// <skein_mentioned_session> XML on the harness turn copy only without polluting persisted events.
// For Kind == ContextAttachmentRole ("role"), Path holds the canonical model role slug (e.g. "task", "review")
// and Content optionally carries a clean target summary (e.g. "droid/deepseek-v4.1-flash-1017") on the wire/timeline;
// the daemon hydrates a concise <skein_mentioned_role> XML directive on the harness turn copy only.
type ContextAttachment struct {
	Kind      string `json:"kind"` // "file" | "session" | "role" | "range" | "diff_annotation" | "handoff"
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

// PeerPolicyMode controls how sibling sessions within a project may observe, message,
// and wake one another.
type PeerPolicyMode string

const (
	PeerPolicyOff             PeerPolicyMode = "off"
	PeerPolicyAmbientRead     PeerPolicyMode = "ambient_read"
	PeerPolicyAskOnWake       PeerPolicyMode = "ask_on_wake"
	PeerPolicyAutoCollaborate PeerPolicyMode = "auto_collaborate"
)

// Valid reports whether m is a supported PeerPolicyMode.
func (m PeerPolicyMode) Valid() bool {
	switch m {
	case PeerPolicyOff, PeerPolicyAmbientRead, PeerPolicyAskOnWake, PeerPolicyAutoCollaborate:
		return true
	default:
		return false
	}
}

// PeerAmbientMode controls whether ambient <skein_workspace_peers> context is injected.
type PeerAmbientMode string

const (
	PeerAmbientOff   PeerAmbientMode = "off"
	PeerAmbientDelta PeerAmbientMode = "delta"
)

// Valid reports whether m is a supported PeerAmbientMode.
func (m PeerAmbientMode) Valid() bool {
	switch m {
	case PeerAmbientOff, PeerAmbientDelta:
		return true
	default:
		return false
	}
}

// Validated guardrail bounds for PeerPolicy integer settings.
const (
	PeerDefaultMaxHopDepth     = 4
	PeerMinMaxHopDepth         = 1
	PeerMaxMaxHopDepth         = 8
	PeerDefaultTokenCap        = 400
	PeerMinTokenCap            = 128
	PeerMaxTokenCap            = 2000
	PeerDefaultWakeCooldownSec = 5
	PeerMinWakeCooldownSec     = 0
	PeerMaxWakeCooldownSec     = 300
)

// PeerPolicy defines effective peer collaboration guardrails at host or project scope.
type PeerPolicy struct {
	Policy          PeerPolicyMode  `json:"policy"`
	Ambient         PeerAmbientMode `json:"ambient"`
	SteerOnConflict bool            `json:"steer_on_conflict"`
	MaxHopDepth     int             `json:"max_hop_depth"`
	TokenCap        int             `json:"token_cap"`
	WakeCooldownSec int             `json:"wake_cooldown_sec"`
}

// DefaultPeerPolicy returns the Phase 1+2 default peer collaboration policy.
func DefaultPeerPolicy() PeerPolicy {
	return PeerPolicy{
		Policy:          PeerPolicyAutoCollaborate,
		Ambient:         PeerAmbientDelta,
		SteerOnConflict: true,
		MaxHopDepth:     PeerDefaultMaxHopDepth,
		TokenCap:        PeerDefaultTokenCap,
		WakeCooldownSec: PeerDefaultWakeCooldownSec,
	}
}

// Validate checks that all PeerPolicy enum values and numeric bounds are valid.
func (p PeerPolicy) Validate() error {
	if !p.Policy.Valid() {
		return NewRPCError(CodeInvalidParams, ErrInvalidParams, "invalid peer policy mode", map[string]any{"policy": string(p.Policy)})
	}
	if !p.Ambient.Valid() {
		return NewRPCError(CodeInvalidParams, ErrInvalidParams, "invalid peer ambient mode", map[string]any{"ambient": string(p.Ambient)})
	}
	if p.MaxHopDepth < PeerMinMaxHopDepth || p.MaxHopDepth > PeerMaxMaxHopDepth {
		return NewRPCError(CodeInvalidParams, ErrInvalidParams, "max_hop_depth out of range", map[string]any{
			"max_hop_depth": p.MaxHopDepth,
			"min":           PeerMinMaxHopDepth,
			"max":           PeerMaxMaxHopDepth,
		})
	}
	if p.TokenCap < PeerMinTokenCap || p.TokenCap > PeerMaxTokenCap {
		return NewRPCError(CodeInvalidParams, ErrInvalidParams, "token_cap out of range", map[string]any{
			"token_cap": p.TokenCap,
			"min":       PeerMinTokenCap,
			"max":       PeerMaxTokenCap,
		})
	}
	if p.WakeCooldownSec < PeerMinWakeCooldownSec || p.WakeCooldownSec > PeerMaxWakeCooldownSec {
		return NewRPCError(CodeInvalidParams, ErrInvalidParams, "wake_cooldown_sec out of range", map[string]any{
			"wake_cooldown_sec": p.WakeCooldownSec,
			"min":               PeerMinWakeCooldownSec,
			"max":               PeerMaxWakeCooldownSec,
		})
	}
	return nil
}

// PeerPresence summarizes a sibling session's live workspace activity for peer awareness.
type PeerPresence struct {
	SessionID     string        `json:"session_id"`
	ProjectID     string        `json:"project_id"`
	Title         string        `json:"title"`
	Harness       HarnessKind   `json:"harness"`
	Model         string        `json:"model,omitempty"`
	Role          string        `json:"role,omitempty"`
	Ephemeral     bool          `json:"ephemeral,omitempty"`
	WorktreeID    string        `json:"worktree_id,omitempty"`
	Branch        string        `json:"branch,omitempty"`
	WorktreePath  string        `json:"worktree_path,omitempty"`
	Status        SessionStatus `json:"status"`
	ActiveTool    string        `json:"active_tool,omitempty"`
	CurrentIntent string        `json:"current_intent,omitempty"`
	TouchedFiles  []string      `json:"touched_files,omitempty"`
	ClaimedPaths  []string      `json:"claimed_paths,omitempty"`
	LastSeq       uint64        `json:"last_seq"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

// PeerClaim records an advisory file or glob path claim held by a session.
type PeerClaim struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	SessionID string    `json:"session_id"`
	PathGlob  string    `json:"path_glob"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// FileOverlap describes a file currently touched or claimed by multiple sibling sessions.
type FileOverlap struct {
	ProjectID     string    `json:"project_id"`
	FilePath      string    `json:"file_path"`
	SessionIDs    []string  `json:"session_ids"`
	SessionTitles []string  `json:"session_titles,omitempty"`
	Branches      []string  `json:"branches,omitempty"`
	SameWorktree  bool      `json:"same_worktree"`
	DetectedAt    time.Time `json:"detected_at"`
}

// PeerMessageKind categorizes a message exchanged over the workspace peer mailbox.
type PeerMessageKind string

const (
	PeerMsgInfo     PeerMessageKind = "info"
	PeerMsgQuestion PeerMessageKind = "question"
	PeerMsgAnswer   PeerMessageKind = "answer"
	PeerMsgAlert    PeerMessageKind = "alert"
	PeerMsgHandoff  PeerMessageKind = "handoff"
	PeerMsgClaim    PeerMessageKind = "claim"
	PeerMsgSpawn    PeerMessageKind = "spawn"
)

// Valid reports whether k is a supported PeerMessageKind.
func (k PeerMessageKind) Valid() bool {
	switch k {
	case PeerMsgInfo, PeerMsgQuestion, PeerMsgAnswer, PeerMsgAlert, PeerMsgHandoff, PeerMsgClaim, PeerMsgSpawn:
		return true
	default:
		return false
	}
}

// PeerMessage represents a persisted peer-to-peer or project broadcast mailbox entry.
type PeerMessage struct {
	ID            string          `json:"id"`
	ProjectID     string          `json:"project_id"`
	FromSessionID string          `json:"from_session_id"`
	FromTitle     string          `json:"from_title,omitempty"`
	FromHarness   HarnessKind     `json:"from_harness,omitempty"`
	FromBranch    string          `json:"from_branch,omitempty"`
	ToSessionID   string          `json:"to_session_id,omitempty"`
	ToTitle       string          `json:"to_title,omitempty"`
	ToHarness     HarnessKind     `json:"to_harness,omitempty"`
	ToBranch      string          `json:"to_branch,omitempty"`
	Kind          PeerMessageKind `json:"kind"`
	ReplyToID     string          `json:"reply_to_id,omitempty"`
	Body          string          `json:"body"`
	Artifacts     []string        `json:"artifacts,omitempty"`
	HopDepth      int             `json:"hop_depth,omitempty"`
	DeliveredSeq  uint64          `json:"delivered_seq,omitempty"`
	ReadAt        *time.Time      `json:"read_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}
