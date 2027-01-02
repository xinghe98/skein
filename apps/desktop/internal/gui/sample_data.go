package gui

import (
	"encoding/json"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

type projectGroup struct {
	ID            string
	HostID        string
	Name          string
	HostCapsule   string
	RootPath      string
	DefaultBranch string
	WorkspaceKind protocol.WorkspaceKind
	IconPNGBase64 string
	IconHash      string
	SortOrder     int
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Worktrees     []protocol.WorktreeInfo
	Branches      []protocol.BranchRef
	Threads       []*threadItem
}

func (pg *projectGroup) IsGit() bool {
	if pg == nil {
		return true
	}
	return pg.WorkspaceKind == "" || pg.WorkspaceKind == protocol.WorkspaceKindGit
}

func (pg *projectGroup) EffectiveWorkspaceKind() protocol.WorkspaceKind {
	if pg != nil && pg.WorkspaceKind == protocol.WorkspaceKindFolder {
		return protocol.WorkspaceKindFolder
	}
	return protocol.WorkspaceKindGit
}

type threadItem struct {
	ID                  string
	ProjectID           string
	ProjectName         string
	IconPNGBase64       string
	IconHash            string
	HostID              string
	HostCapsule         string
	ParentSessionID     string
	WorktreeID          string
	WorktreeName        string
	WorktreePath        string
	BranchName          string
	BaseBranch          string
	IsMainWorktree      bool
	SharedWorktreeCount int
	Title               string
	Age                 string
	CreatedAt           time.Time
	UpdatedAt           time.Time
	LastCompletedAt     *time.Time
	Harness             protocol.HarnessKind
	LastTurnHarness     protocol.HarnessKind
	UsedHarnesses       []protocol.HarnessKind
	Role                string
	Ephemeral           bool
	ModelLabel          string
	ReasoningEffort     string
	AccessMode          protocol.AccessMode
	Status              protocol.SessionStatus
	TimelineIncomplete  bool
	Unread              bool
	Muted               bool
	Pinned              bool
	Archived            bool
	Capabilities        protocol.Capabilities
	SourceContext       *protocol.SessionSourceContext
	QueuedTurns         []client.QueuedTurn
	Additions           int
	Deletions           int
	RawPatch            string
	PendingApproval     *protocol.ApprovalRequest
	LastError           *protocol.SessionErrorPayload
	OverlapCount        int
	PeerOverlaps        []protocol.FileOverlap
	PeerPresence        *protocol.PeerPresence
	// TimelineToolActive caches client.SessionTimelineHasOpenToolStep for the
	// last projected timeline; incremental syncs that omit the timeline keep it.
	TimelineToolActive  bool
	BackgroundSubagents  int
	BackgroundTools      int
	BackgroundActivities []protocol.BackgroundActivity
	ContextUsage         *client.ContextWindowUsage
	Messages            []*timelineMessage
}

func (th *threadItem) effectiveLastTurnHarness() protocol.HarnessKind {
	if th == nil {
		return ""
	}
	if h := protocol.HarnessKind(strings.TrimSpace(string(th.LastTurnHarness))); h != "" {
		return h
	}
	return protocol.HarnessKind(strings.TrimSpace(string(th.Harness)))
}

func (th *threadItem) effectiveCompletedAt() time.Time {
	if th == nil {
		return time.Time{}
	}
	return client.EffectiveSessionCompletedAt(th.LastCompletedAt, th.UpdatedAt, th.CreatedAt)
}

func (th *threadItem) displayHarnesses() []protocol.HarnessKind {
	if th == nil {
		return nil
	}
	return client.SessionDisplayHarnesses(protocol.Session{
		Harness:         th.Harness,
		LastTurnHarness: th.LastTurnHarness,
		UsedHarnesses:   th.UsedHarnesses,
	})
}

func (th *threadItem) displayHarnessesKey() string {
	list := th.displayHarnesses()
	if len(list) == 0 {
		return ""
	}
	parts := make([]string, len(list))
	for i, h := range list {
		parts[i] = string(h)
	}
	return strings.Join(parts, ",")
}

func (th *threadItem) SourceBranch() string {
	if th == nil {
		return ""
	}
	if th.SourceContext != nil && strings.TrimSpace(th.SourceContext.Branch) != "" {
		return strings.TrimSpace(th.SourceContext.Branch)
	}
	return strings.TrimSpace(th.BranchName)
}

func (th *threadItem) NeedsAttention() bool {
	if th == nil {
		return false
	}
	return th.PendingApproval != nil ||
		th.Status == protocol.SessionWaitingApproval ||
		th.Status == protocol.SessionError
}

func (th *threadItem) ProjectMonogram() string {
	if th == nil {
		return "S"
	}
	name := strings.TrimSpace(th.ProjectName)
	for _, r := range name {
		return string(unicode.ToUpper(r))
	}
	return "S"
}

func (pg *projectGroup) ProjectMonogram() string {
	if pg == nil {
		return "S"
	}
	name := strings.TrimSpace(pg.Name)
	for _, r := range name {
		return string(unicode.ToUpper(r))
	}
	return "S"
}

type timelinePeerCard struct {
	MessageID              string
	ProjectID              string
	Direction              client.PeerDirection
	CounterpartSessionID   string
	CounterpartTitle       string
	CounterpartHarness     protocol.HarnessKind
	CounterpartBranch      string
	FromSessionID          string
	FromTitle              string
	FromHarness            protocol.HarnessKind
	FromBranch             string
	ToSessionID            string
	ToTitle                string
	ToHarness              protocol.HarnessKind
	ToBranch               string
	Kind                   protocol.PeerMessageKind
	ReplyToID              string
	ReplyToSender          string
	ReplyToSenderSessionID string
	ReplyToPreview         string
	Body                   string
	Summary                string
	Artifacts              []string
	HopDepth               int
	WokeTurn               bool
	SteeredTurn            bool
	Replies                client.PeerRepliesSummary
	DeliveredSeq           uint64
	CreatedAt              time.Time
}

type timelineMessage struct {
	ID               int
	MsgKey           string
	TurnID           string
	Role             protocol.MessageRole
	Harness          protocol.HarnessKind
	Attachments      []string
	RawAttachments   []protocol.ContextAttachment
	ThoughtSec       string
	ThoughtText      string
	ThoughtOpen      bool
	ThoughtStreaming bool
	ThoughtStartedAt time.Time
	WorkLogFiles     string
	WorkLogAdd       int
	WorkLogDel       int
	WorkLogEntries   []protocol.WorkLogPayload
	ToolCalls        []client.ToolCallState
	Activity         client.ActivitySummary
	PeerCard         *timelinePeerCard
	PeerTrigger      *client.PeerTurnTrigger
	TurnMetrics      *client.TurnMetrics
	Content          string
	Done             bool
	StopReason       string
	ShowFilesChip    bool
	FilesChanged     int // per-message diff snapshot (pool_bridge), rendered by the inline Diff summary
	DiffAdd          int
	DiffDel          int
	IsOptimistic     bool
	ClientMsgID      string
	DeliveryFailed   bool
	Steered          bool
}

type diffNote struct {
	ID      int
	FileIdx int
	Side    editor.DiffSide
	Line    int
	Text    string
}

func seedSmokeProjects() ([]*projectGroup, []protocol.DiffFileStat, []protocol.PlanStep) {
	capsFull := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}

	smokeBaseTime := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	sshToolCalls := []client.ToolCallState{
		{
			ToolCallID: "smoke-tc-read",
			Seq:        1,
			TurnID:     "smoke-turn-1",
			Name:       "read_file",
			Kind:       "read",
			Input:      json.RawMessage(`{"path":"internal/transport/tls.go","start_line":1,"end_line":40}`),
			Output:     "Read 40 lines from internal/transport/tls.go",
			Locations:  []protocol.FileLocation{{Path: "internal/transport/tls.go", StartLine: 1, EndLine: 40}},
			Status:     "done",
			Timestamp:  smokeBaseTime,
			UpdatedAt:  smokeBaseTime.Add(180 * time.Millisecond),
		},
		{
			ToolCallID: "smoke-tc-cmd",
			Seq:        2,
			TurnID:     "smoke-turn-1",
			Name:       "bash",
			Kind:       "execute",
			Input:      json.RawMessage(`{"command":"go test -race ./internal/transport/..."}`),
			Output:     "ok  \tgithub.com/xinghe98/skein/internal/transport\t1.412s",
			Status:     "done",
			Timestamp:  smokeBaseTime.Add(300 * time.Millisecond),
			UpdatedAt:  smokeBaseTime.Add(1710 * time.Millisecond),
		},
	}
	sshWorkLogs := []protocol.WorkLogPayload{
		{
			EntryID:   "smoke-wl-edit",
			TurnID:    "smoke-turn-1",
			Kind:      "edit",
			Title:     "Implemented Ed25519 pinning & SSH keepalive",
			Summary:   "Added VerifyConnection SHA-256 check and 15s keepalive loop",
			FilePaths: []string{"internal/transport/ssh.go", "internal/transport/tls.go"},
			Additions: 138,
			Deletions: 7,
			Status:    "done",
		},
	}
	sshActivity := client.SummarizeActivity(sshToolCalls, sshWorkLogs)

	sshThread := &threadItem{
		ID:                  "sess-ssh-pinning",
		ProjectID:           "proj-api",
		ProjectName:         "api-srv",
		HostID:              "host-devbox",
		HostCapsule:         "devbox·SSH",
		WorktreeID:          "wt-api-auth",
		WorktreeName:        "wt-auth",
		WorktreePath:        "/srv/workspace/api-srv",
		BranchName:          "feat/wss",
		BaseBranch:          "main",
		IsMainWorktree:      false,
		SharedWorktreeCount: 1,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     "/srv/workspace/api-srv",
			WorktreePath: "/srv/workspace/api-srv",
			Branch:       "feat/wss",
		},
		Title:           "SSH keepalive & Ed25519 pinning",
		Age:             "now",
		CreatedAt:       smokeBaseTime.Add(-3 * time.Hour),
		UpdatedAt:       smokeBaseTime.Add(-1 * time.Minute),
		Harness:         protocol.HarnessOMP,
		ModelLabel:      "anthropic/claude-opus-4-6",
		ReasoningEffort: "high",
		AccessMode:      protocol.AccessFullAuto,
		Status:          protocol.SessionWaitingApproval,
		Capabilities:    capsFull,
		Additions:       138,
		Deletions:       7,
		ContextUsage:    client.BuildContextWindowUsage(48_200, 200_000, "anthropic/claude-opus-4-6", false, false),
		PendingApproval: &protocol.ApprovalRequest{
			ApprovalID: "appr-01",
			SessionID:  "sess-ssh-pinning",
			Kind:       protocol.ApprovalCommand,
			Command:    "go test -race ./internal/transport/...",
			Options: []protocol.ApprovalDecision{
				protocol.DecisionApproveOnce,
				protocol.DecisionApproveSession,
				protocol.DecisionDeny,
			},
		},
		Messages: []*timelineMessage{
			{
				ID:          1,
				Role:        protocol.RoleUser,
				Attachments: []string{"@tls.go", "@ssh.go"},
				Content:     "Add Ed25519 SHA-256 certificate fingerprint pinning and SSH keepalive loop with zero cloud relay.",
				Done:        true,
			},
			{
				ID:             2,
				TurnID:         "smoke-turn-1",
				Role:           protocol.RoleAssistant,
				Harness:        protocol.HarnessOMP,
				ThoughtSec:     "1.4",
				ThoughtText:    "Verifying SHA-256 SPKI digest inside tls.Config.VerifyConnection and scheduling 15s SSH keepalive requests before triggering after_seq catch-up.",
				WorkLogFiles:   "ssh.go, tls.go",
				WorkLogAdd:     138,
				WorkLogDel:     7,
				WorkLogEntries: sshWorkLogs,
				ToolCalls:      sshToolCalls,
				Activity:       sshActivity,
				TurnMetrics: &client.TurnMetrics{
					TokensPerSec:    78.4,
					TotalTokens:     12840,
					InputTokens:     9620,
					OutputTokens:    2180,
					ReasoningTokens: 440,
					CachedTokens:    600,
					DurationMs:      4820,
					ActiveStreamMs:  3340,
					TTFTMs:          410,
				},
				Done:          true,
				ShowFilesChip: true,
				FilesChanged:  2,
				DiffAdd:       138,
				DiffDel:       7,
				Content: "Completed self-signed **Ed25519** fingerprint pinning and SSH tunnel keepalive:\n\n" +
					"- Verified peer certificate `SHA-256` digest during TLS handshake (pinned Ed25519 SPKI digest).\n" +
					"- Added 15s SSH keepalive probes; 3 consecutive timeouts trigger automatic reconnect + `after_seq` cursor replay.\n\n" +
					"```go\nfunc verifyPinnedCert(expected string) func(tls.ConnectionState) error {\n\treturn func(cs tls.ConnectionState) error {\n\t\tif len(cs.PeerCertificates) == 0 {\n\t\t\treturn errMissingPeerCert\n\t\t}\n\t\tsum := sha256.Sum256(cs.PeerCertificates[0].Raw)\n\t\tif \"sha256:\"+hex.EncodeToString(sum[:]) != expected {\n\t\t\treturn errFingerprintMismatch\n\t\t}\n\t\treturn nil\n\t}\n}\n```",
			},
		},
	}

	skeinSmokeCompleted := smokeBaseTime.Add(-8 * time.Minute)
	skeinSmoke := &threadItem{
		ID:                  "sess-mygo-smoke",
		ProjectID:           "proj-skein",
		ProjectName:         "skein",
		HostID:              "host-local",
		HostCapsule:         "local",
		WorktreeID:          "wt-skein-main",
		WorktreeName:        "main",
		WorktreePath:        "~/workspace/skein",
		BranchName:          "main",
		BaseBranch:          "main",
		IsMainWorktree:      true,
		SharedWorktreeCount: 1,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     "~/workspace/skein",
			WorktreePath: "~/workspace/skein",
			Branch:       "main",
		},
		Title:           "MyGo D3D11 120Hz smoke check",
		Age:             "8m",
		CreatedAt:       smokeBaseTime.Add(-20 * time.Minute),
		UpdatedAt:       skeinSmokeCompleted,
		LastCompletedAt: &skeinSmokeCompleted,
		Harness:         protocol.HarnessCodex,
		ModelLabel:      "gpt-5.3-codex",
		ReasoningEffort: "medium",
		AccessMode:      protocol.AccessAutoEdit,
		Status:          protocol.SessionIdle,
		Capabilities:    capsFull,
		Additions:       64,
		Deletions:       0,
		ContextUsage:    client.BuildContextWindowUsage(164_000, 400_000, "gpt-5.3-codex", false, false),
		Messages: []*timelineMessage{
			{
				ID:      10,
				Role:    protocol.RoleUser,
				Content: "Verify Direct3D 11 native frame budget, bilingual i18n hot-switch, and Colemak-NEUI modal bindings.",
				Done:    true,
			},
			{
				ID:         11,
				TurnID:     "smoke-turn-codex-1",
				Role:       protocol.RoleAssistant,
				Harness:    protocol.HarnessCodex,
				ThoughtSec: "0.8",
				TurnMetrics: &client.TurnMetrics{
					TokensPerSec:   112.0,
					TotalTokens:    8640,
					InputTokens:    6100,
					OutputTokens:   1540,
					CachedTokens:   1000,
					DurationMs:     1380,
					ActiveStreamMs: 1380,
					TTFTMs:         280,
				},
				Done: true,
				Content: "Native window initialized with `CGO_ENABLED=0`:\n\n" +
					"1. **ActionRegistry** decouples all modal keys (`qwerty-hjkl` ↔ `colemak-neui`).\n" +
					"2. **IME Guard** sets `InputMethod(false)` in `NORMAL` mode and enables IME in `INSERT` mode.\n" +
					"3. **ICU Catalogs** switch `en-US` and `zh-CN` on every frame with zero allocation.",
			},
		},
	}

	agyCompleted := smokeBaseTime.Add(-1 * time.Hour)
	agyThread := &threadItem{
		ID:                  "sess-agy-acp",
		ProjectID:           "proj-trainer",
		ProjectName:         "trainer",
		HostID:              "host-lab",
		HostCapsule:         "lab·Relay(E2EE)",
		WorktreeID:          "wt-trainer-eval",
		WorktreeName:        "wt-eval",
		WorktreePath:        "/opt/lab/trainer",
		BranchName:          "feat/acp-driver",
		BaseBranch:          "main",
		IsMainWorktree:      false,
		SharedWorktreeCount: 1,
		SourceContext: &protocol.SessionSourceContext{
			RepoRoot:     "/opt/lab/trainer",
			WorktreePath: "/opt/lab/trainer",
			Branch:       "feat/acp-driver",
		},
		Title:           "Antigravity ACP stdio adapter",
		Age:             "1h",
		CreatedAt:       smokeBaseTime.Add(-2 * time.Hour),
		UpdatedAt:       agyCompleted,
		LastCompletedAt: &agyCompleted,
		Harness:         protocol.HarnessAntigravity,
		ModelLabel:      "gemini-4-neon",
		ReasoningEffort: "high",
		AccessMode:      protocol.AccessPlan,
		Status:          protocol.SessionIdle,
		Capabilities:    capsFull,
		Additions:       42,
		Deletions:       3,
		ContextUsage:    client.BuildContextWindowUsage(142_000, 1_000_000, "gemini-4-neon", false, false),
		Messages: []*timelineMessage{
			{
				ID:      20,
				Role:    protocol.RoleUser,
				Content: "Ensure Antigravity adapter strictly invokes `agy acp --stdio --disable-telemetry`.",
				Done:    true,
			},
			{
				ID:      21,
				TurnID:  "smoke-turn-agy-1",
				Role:    protocol.RoleAssistant,
				Harness: protocol.HarnessAntigravity,
				TurnMetrics: &client.TurnMetrics{
					TokensPerSec:   64.5,
					TotalTokens:    5420,
					InputTokens:    4200,
					OutputTokens:   1220,
					DurationMs:     1890,
					ActiveStreamMs: 1890,
					TTFTMs:         360,
				},
				Done:    true,
				Content: "Confirmed: `adapter.ValidateAntigravityArgs` blocks `-p` / `--print` with `ERR_ANTIGRAVITY_PRINT_BLOCKED`.",
			},
		},
	}

	groups := []*projectGroup{
		{
			ID:            "proj-skein",
			HostID:        "host-local",
			Name:          "skein",
			HostCapsule:   "local",
			RootPath:      "~/workspace/skein",
			DefaultBranch: "main",
			Worktrees: []protocol.WorktreeInfo{
				{ID: "wt-skein-main", ProjectID: "proj-skein", Name: "main", Path: "~/workspace/skein", Branch: "main", BaseBranch: "main", IsMain: true},
			},
			Branches: []protocol.BranchRef{
				{Name: "main", Current: true, IsDefault: true, WorktreeID: "wt-skein-main", WorktreePath: "~/workspace/skein"},
				{Name: "feat/composer-controls"},
			},
			Threads: []*threadItem{skeinSmoke},
		},
		{
			ID:            "proj-api",
			HostID:        "host-devbox",
			Name:          "api-srv",
			HostCapsule:   "devbox·SSH",
			RootPath:      "/srv/workspace/api-srv",
			DefaultBranch: "main",
			Worktrees: []protocol.WorktreeInfo{
				{ID: "wt-api-main", ProjectID: "proj-api", Name: "main", Path: "/srv/workspace/api-srv", Branch: "main", BaseBranch: "main", IsMain: true},
				{ID: "wt-api-auth", ProjectID: "proj-api", Name: "wt-auth", Path: "/srv/workspace/api-srv/.worktrees/wt-auth", Branch: "feat/wss", BaseBranch: "main", IsMain: false},
			},
			Branches: []protocol.BranchRef{
				{Name: "feat/wss", Current: true, WorktreeID: "wt-api-auth", WorktreePath: "/srv/workspace/api-srv/.worktrees/wt-auth"},
				{Name: "main", IsDefault: true, WorktreeID: "wt-api-main", WorktreePath: "/srv/workspace/api-srv"},
				{Name: "fix/keepalive-backoff"},
			},
			Threads: []*threadItem{sshThread},
		},
		{
			ID:            "proj-trainer",
			HostID:        "host-lab",
			Name:          "trainer",
			HostCapsule:   "lab·Relay(E2EE)",
			RootPath:      "/opt/lab/trainer",
			DefaultBranch: "main",
			Worktrees: []protocol.WorktreeInfo{
				{ID: "wt-trainer-main", ProjectID: "proj-trainer", Name: "main", Path: "/opt/lab/trainer", Branch: "main", BaseBranch: "main", IsMain: true},
				{ID: "wt-trainer-eval", ProjectID: "proj-trainer", Name: "wt-eval", Path: "/opt/lab/trainer/.worktrees/wt-eval", Branch: "feat/acp-driver", BaseBranch: "main", IsMain: false},
			},
			Branches: []protocol.BranchRef{
				{Name: "feat/acp-driver", Current: true, WorktreeID: "wt-trainer-eval", WorktreePath: "/opt/lab/trainer/.worktrees/wt-eval"},
				{Name: "main", IsDefault: true, WorktreeID: "wt-trainer-main", WorktreePath: "/opt/lab/trainer"},
			},
			Threads: []*threadItem{agyThread},
		},
	}

	files := []protocol.DiffFileStat{
		{Path: "internal/transport/ssh.go", Status: "M", Additions: 92, Deletions: 4},
		{Path: "internal/transport/tls.go", Status: "M", Additions: 46, Deletions: 3},
	}

	plan := []protocol.PlanStep{
		{ID: "0.1", Title: "Initialize go.mod, mygo.json & bilingual locales", Status: "done"},
		{ID: "0.2", Title: "Freeze pkg/protocol DTOs & Antigravity ACP guard", Status: "done"},
		{ID: "0.3", Title: "Verify Skein native window & 120Hz frame stats", Status: "in_progress"},
	}

	return groups, files, plan
}

// seedOfflineSmokeHarnesses provides demo catalog data ONLY when running in pure
// offline smoke mode without any attached *client.Pool / daemon host. When a live
// daemon is connected, ModelPicker exclusively displays models discovered by the daemon.
func seedOfflineSmokeHarnesses() []protocol.HarnessInfo {
	return []protocol.HarnessInfo{
		{
			Kind:          protocol.HarnessCodex,
			DisplayName:   "Codex",
			Available:     true,
			CatalogStatus: "ready",
			Models: []protocol.ModelInfo{
				{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Provider: "OpenAI", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high", "xhigh"}, Default: true},
				{ID: "gpt-5.2-codex", DisplayName: "GPT-5.2 Codex", Provider: "OpenAI", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high"}},
			},
		},
		{
			Kind:          protocol.HarnessOMP,
			DisplayName:   "OMP",
			Available:     true,
			CatalogStatus: "ready",
			Models: []protocol.ModelInfo{
				{ID: "anthropic/claude-opus-4-6", DisplayName: "Claude Opus 4.6", Provider: "Anthropic", ReasoningEffort: "high", Efforts: []string{"off", "minimal", "low", "medium", "high", "xhigh"}, Default: true},
				{ID: "anthropic/claude-sonnet-4-5", DisplayName: "Claude Sonnet 4.5", Provider: "Anthropic", ReasoningEffort: "medium", Efforts: []string{"off", "minimal", "low", "medium", "high"}},
			},
		},
		{
			Kind:          protocol.HarnessOpenCode,
			DisplayName:   "OpenCode",
			Available:     true,
			CatalogStatus: "ready",
			Models: []protocol.ModelInfo{
				{ID: "anthropic/claude-sonnet-4-5", DisplayName: "Claude Sonnet 4.5", Provider: "Anthropic", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high"}, Default: true},
				{ID: "opencode/big-pickle", DisplayName: "Big Pickle", Provider: "OpenCode"},
			},
		},
		{
			Kind:          protocol.HarnessAntigravity,
			DisplayName:   "Antigravity",
			Available:     true,
			CatalogStatus: "ready",
			Models: []protocol.ModelInfo{
				{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon", Provider: "Google", ReasoningEffort: "high", Efforts: []string{"low", "medium", "high", "xhigh"}, Default: true},
				{ID: "gemini-4-carbon", DisplayName: "Gemini 4 Carbon", Provider: "Google", ReasoningEffort: "medium", Efforts: []string{"low", "medium", "high"}},
			},
		},
		{
			Kind:          protocol.HarnessDroid,
			DisplayName:   "Droid",
			Available:     true,
			CatalogStatus: "ready",
			Models: []protocol.ModelInfo{
				{ID: "claude-opus-5-5", DisplayName: "Opus 5.5", Provider: "Anthropic", ReasoningEffort: "high", Efforts: []string{"low", "medium", "high", "xhigh", "max"}, Default: true},
				{ID: "auto", DisplayName: "Auto Model", Provider: "Factory"},
			},
		},
	}
}

type sampleDiffSource struct {
	Path string
	Old  string
	New  string
}

var sampleDiffSources = []sampleDiffSource{
	{
		Path: "internal/transport/ssh.go",
		Old: `package transport

import (
	"context"
	"net"

	"golang.org/x/crypto/ssh"
)

type SSHConfig struct {
	Addr               string
	RemoteLoopbackAddr string
	ClientConfig       *ssh.ClientConfig
}

func DialRemoteDaemon(ctx context.Context, cfg SSHConfig) (net.Conn, error) {
	_ = ctx
	client, err := ssh.Dial("tcp", cfg.Addr, cfg.ClientConfig)
	if err != nil {
		return nil, err
	}
	return client.Dial("tcp", cfg.RemoteLoopbackAddr)
}
`,
		New: `package transport

import (
	"context"
	"net"
	"time"

	"golang.org/x/crypto/ssh"
)

type SSHConfig struct {
	Addr               string
	RemoteLoopbackAddr string
	ClientConfig       *ssh.ClientConfig
}

func DialRemoteDaemon(ctx context.Context, cfg SSHConfig) (net.Conn, error) {
	client, err := dialWithTimeout(ctx, "tcp", cfg.Addr, cfg.ClientConfig)
	if err != nil {
		return nil, err
	}
	go keepAliveLoop(ctx, client, 15*time.Second, 3)
	return client.Dial("tcp", cfg.RemoteLoopbackAddr)
}

func keepAliveLoop(ctx context.Context, c *ssh.Client, interval time.Duration, maxMiss int) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	// Trigger after_seq catch-up once tunnel reconnects.
	_ = c
	_ = maxMiss
}
`,
	},
	{
		Path: "internal/transport/tls.go",
		Old: `package transport

import "crypto/tls"

func PinnedTLSConfig(expectedFingerprint string) *tls.Config {
	_ = expectedFingerprint
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true,
		VerifyConnection:   nil,
	}
}
`,
		New: `package transport

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
)

func PinnedTLSConfig(expectedFingerprint string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // Verified strictly by SHA-256 fingerprint below
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return ErrNoPeerCertificate
			}
			sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
			if "sha256:"+hex.EncodeToString(sum[:]) != expectedFingerprint {
				return ErrFingerprintMismatch
			}
			return nil
		},
	}
}
`,
	},
}

var cannedStreamReplies = []string{
	"Received! Streaming via **MyGo `ui/markdown`** on Direct3D 11:\n\n" +
		"```go\n// Zero WebView, zero CGo, language-neutral RPC contract.\nresp, err := protocol.NewResponse(req.ID, handshake)\n```\n\n" +
		"- Try toggling **`zh-CN` ↔ `en-US`** or **`qwerty-hjkl` ↔ `colemak-neui`** in Settings.\n" +
		"- Press `<Esc>` to enter `NORMAL` mode (`InputMethod(false)`) and navigate threads.",
	"### Frame Budget & Isolation\n\n" +
		"| Layer | Package | MyGo Dependency |\n" +
		"| --- | --- | --- |\n" +
		"| Protocol | `pkg/protocol` | None |\n" +
		"| Daemon | `cmd/skeind` | **Forbidden** |\n" +
		"| Mobile SDK | `pkg/mobile` | **Forbidden** |\n" +
		"| Thin Desktop | `apps/desktop` | `ui`, `markdown`, `editor`, `terminal` |\n",
}
