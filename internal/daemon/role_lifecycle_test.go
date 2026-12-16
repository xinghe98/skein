package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

// -----------------------------------------------------------------------------
// Rich Telemetry & Approval Mock Driver for Wave 2 Role / Subagent Tests
// -----------------------------------------------------------------------------

type roleRichDriver struct {
	kind protocol.HarnessKind

	mu             sync.Mutex
	models         []protocol.ModelInfo
	requireApprove bool
	streamDelay    time.Duration
	finalReply     string
	usage          *protocol.TokenUsage
	touchedFile    string
	additions      int
	deletions      int
	emitFatalError string
	handles        []*roleRichHandle
}

func newRoleRichDriver(kind protocol.HarnessKind) *roleRichDriver {
	return &roleRichDriver{
		kind:        kind,
		streamDelay: 25 * time.Millisecond,
		finalReply:  "subagent finished cleanly",
	}
}

func (d *roleRichDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *roleRichDriver) SetModels(models []protocol.ModelInfo) {
	d.mu.Lock()
	d.models = adapter.CloneModelInfos(models)
	d.mu.Unlock()
}

func (d *roleRichDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	d.mu.Lock()
	models := adapter.CloneModelInfos(d.models)
	d.mu.Unlock()
	info := protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "RoleRich " + string(d.kind),
		Available:   true,
		Version:     "role-rich-1.0",
		Models:      models,
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}
	if len(models) > 0 {
		info.CatalogStatus = daemon.CatalogStatusReady
	}
	return info, nil
}

func (d *roleRichDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	d.mu.Lock()
	reqApprove := d.requireApprove
	delay := d.streamDelay
	reply := d.finalReply
	var usageCopy *protocol.TokenUsage
	if d.usage != nil {
		u := *d.usage
		usageCopy = &u
	}
	touched := d.touchedFile
	add := d.additions
	del := d.deletions
	fatalErr := d.emitFatalError
	d.mu.Unlock()

	sessCtx, cancel := context.WithCancel(context.Background())
	h := &roleRichHandle{
		kind:           d.kind,
		cfg:            cfg,
		requireApprove: reqApprove,
		streamDelay:    delay,
		finalReply:     reply,
		usage:          usageCopy,
		touchedFile:    touched,
		additions:      add,
		deletions:      del,
		emitFatalError: fatalErr,
		sessCtx:        sessCtx,
		cancel:         cancel,
	}
	d.mu.Lock()
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *roleRichDriver) HandleForSession(sessionID string) *roleRichHandle {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.handles) - 1; i >= 0; i-- {
		if d.handles[i].cfg.SessionID == sessionID {
			return d.handles[i]
		}
	}
	return nil
}

type roleRichHandle struct {
	kind           protocol.HarnessKind
	cfg            adapter.SessionConfig
	requireApprove bool
	streamDelay    time.Duration
	finalReply     string
	usage          *protocol.TokenUsage
	touchedFile    string
	additions      int
	deletions      int
	emitFatalError string

	mu       sync.Mutex
	turnReqs []adapter.TurnRequest

	sessCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	closed  atomic.Bool
}

var (
	_ adapter.SessionHandle       = (*roleRichHandle)(nil)
	_ adapter.ResumeTokenProvider = (*roleRichHandle)(nil)
)

func (h *roleRichHandle) Kind() protocol.HarnessKind { return h.kind }
func (h *roleRichHandle) ResumeToken() string        { return "rtok_" + h.cfg.SessionID }
func (h *roleRichHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func (h *roleRichHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	h.mu.Lock()
	h.turnReqs = append(h.turnReqs, adapter.TurnRequest{
		TurnID:      req.TurnID,
		Prompt:      req.Prompt,
		Attachments: slices.Clone(req.Attachments),
	})
	h.mu.Unlock()

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		start := time.Now()
		if h.streamDelay > 0 {
			select {
			case <-time.After(h.streamDelay):
			case <-h.sessCtx.Done():
				return
			}
		}
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageDelta, req.TurnID, protocol.MessageDeltaPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Delta:     "Analyzing target files... ",
		})
		if h.streamDelay > 0 {
			select {
			case <-time.After(h.streamDelay):
			case <-h.sessCtx.Done():
				return
			}
		}
		if h.touchedFile != "" {
			tcID := "tc_edit_" + req.TurnID
			_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventToolCallStarted, req.TurnID, protocol.ToolCallPayload{
				ToolCallID: tcID,
				Name:       "edit_file",
				Kind:       "edit",
				Status:     "running",
				Locations:  []protocol.FileLocation{{Path: h.touchedFile}},
			})
			_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventToolCallUpdated, req.TurnID, protocol.ToolCallUpdatePayload{
				ToolCallID: tcID,
				Status:     "done",
				Locations:  []protocol.FileLocation{{Path: h.touchedFile}},
				Additions:  h.additions,
				Deletions:  h.deletions,
			})
		}

		if h.emitFatalError != "" {
			_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventSessionError, req.TurnID, protocol.SessionErrorPayload{
				Error:       *protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, h.emitFatalError, nil),
				Recoverable: false,
			})
			return
		}

		stopReason := "end_turn"
		if h.requireApprove && h.cfg.Approvals != nil {
			res, err := h.cfg.Approvals.RequestApproval(h.sessCtx, protocol.ApprovalRequest{
				ApprovalID: "apr_" + req.TurnID,
				SessionID:  h.cfg.SessionID,
				TurnID:     req.TurnID,
				Kind:       protocol.ApprovalCommand,
				Title:      "shell",
				Command:    "go test ./...",
				Boundary:   protocol.BoundaryCommand,
				Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
			})
			if err != nil {
				return
			}
			if res.Decision == protocol.DecisionDeny {
				stopReason = "error"
			}
		}

		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageDelta, req.TurnID, protocol.MessageDeltaPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Delta:     h.finalReply,
		})
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   h.finalReply,
		})

		var uCopy *protocol.TokenUsage
		if h.usage != nil {
			u := *h.usage
			uCopy = &u
		}
		durMs := time.Since(start).Milliseconds()
		if durMs < 50 {
			durMs = 50
		}
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			Harness:    h.kind,
			Model:      h.cfg.Model,
			StopReason: stopReason,
			DurationMs: durMs,
			Usage:      uCopy,
		})
	}()
	return nil
}

func (h *roleRichHandle) SteerTurn(context.Context, adapter.SteerRequest) error      { return nil }
func (h *roleRichHandle) CancelTurn(context.Context, string) error                   { return nil }
func (h *roleRichHandle) SetModel(context.Context, string) error                     { return nil }
func (h *roleRichHandle) SetAccessMode(context.Context, protocol.AccessMode) error   { return nil }
func (h *roleRichHandle) Close() error {
	h.closed.Store(true)
	h.cancel()
	h.wg.Wait()
	return nil
}

func findResolvedRole(t *testing.T, roles []protocol.ResolvedModelRole, name string) protocol.ResolvedModelRole {
	t.Helper()
	for _, r := range roles {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("role %q not found in %+v", name, roles)
	return protocol.ResolvedModelRole{}
}

// -----------------------------------------------------------------------------
// 1. Role Resolution: Primary, Fallbacks, Catalog Checks, Errors, Ordering
// -----------------------------------------------------------------------------

func TestRoleResolverPrimaryFallbackErrorsAndOrdering(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvCodex.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Default: true, Efforts: []string{"low", "medium", "high"}},
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Efforts: []string{"low", "medium"}},
	})
	drvClaude := newPeerTestDriver(protocol.HarnessOMP, true)
	drvClaude.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6", Default: true, Efforts: []string{"medium", "high"}},
	})
	drvDroid := newPeerTestDriver(protocol.HarnessDroid, false)
	drvDroid.SetAvailable(false)

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvCodex, drvClaude, drvDroid},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5 mini", // DisplayName case-insensitive match!
				Effort:  "low",
				When:    "Quick grep, rename, or single-file helper",
			},
			protocol.BuiltinRoleReview: {
				Harness: protocol.HarnessDroid, // unavailable primary -> falls back to claude
				Model:   "droid-fast",
				Fallback: []protocol.ModelRoleTarget{
					{Harness: protocol.HarnessOMP, Model: "CLAUDE-SONNET-4-6", Effort: "high"},
				},
				When: "Read-only code review",
			},
			"zeta": {
				Harness: protocol.HarnessCodex,
				Model:   "missing-primary-model",
				Fallback: []protocol.ModelRoleTarget{
					{Harness: protocol.HarnessCodex, Model: "gpt-5-codex", Effort: "medium"},
				},
				When: "Fallback after missing primary model",
			},
			"alpha": {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "max", // unsupported effort on gpt-5-mini and no fallback
			},
			"broken-harness": {
				Harness: protocol.HarnessDroid,
			},
		},
	})

	rm := srv.RoleManager()
	roles, err := rm.ListResolvedRoles(ctx, false)
	if err != nil {
		t.Fatalf("ListResolvedRoles: %v", err)
	}

	// Canonical order: 4 built-ins first (default, task, review, plan), then custom sorted alphabetically.
	wantOrder := []string{"default", "task", "review", "plan", "alpha", "broken-harness", "zeta"}
	gotOrder := make([]string, len(roles))
	for i, r := range roles {
		gotOrder[i] = r.Name
	}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("expected canonical role order %v, got %v", wantOrder, gotOrder)
	}

	// default & plan are built-in but unconfigured -> not_configured
	defRole := findResolvedRole(t, roles, "default")
	if !defRole.Builtin || defRole.Configured || defRole.Available || defRole.UnavailableReason != daemon.RoleUnavailableNotConfigured {
		t.Fatalf("unexpected default role resolution: %+v", defRole)
	}
	if defRole.Ephemeral {
		t.Fatalf("default role must default to Ephemeral=false")
	}
	planRole := findResolvedRole(t, roles, "plan")
	if !planRole.Builtin || planRole.Configured || planRole.AccessMode != protocol.AccessPlan || !planRole.Ephemeral {
		t.Fatalf("unexpected plan role resolution: %+v", planRole)
	}

	// task hits primary via case-insensitive DisplayName -> canonical model ID
	taskRole := findResolvedRole(t, roles, "task")
	if !taskRole.Builtin || !taskRole.Configured || !taskRole.Available || taskRole.FallbackUsed {
		t.Fatalf("expected task primary hit, got %+v", taskRole)
	}
	if taskRole.EffectiveTarget.Harness != protocol.HarnessCodex || taskRole.EffectiveTarget.Model != "gpt-5-mini" || taskRole.EffectiveTarget.Effort != "low" {
		t.Fatalf("expected canonical effective target codex/gpt-5-mini/low, got %+v", taskRole.EffectiveTarget)
	}
	if !taskRole.Ephemeral {
		t.Fatalf("task role must default to Ephemeral=true")
	}

	// review falls back when primary harness is unavailable, defaults AccessPlan + Ephemeral=true
	rev := findResolvedRole(t, roles, "review")
	if !rev.Available || !rev.FallbackUsed {
		t.Fatalf("expected review fallback hit, got %+v", rev)
	}
	if rev.EffectiveTarget.Harness != protocol.HarnessOMP || rev.EffectiveTarget.Model != "claude-sonnet-4-6" || rev.EffectiveTarget.Effort != "high" {
		t.Fatalf("unexpected review effective target: %+v", rev.EffectiveTarget)
	}
	if rev.AccessMode != protocol.AccessPlan || !rev.Ephemeral {
		t.Fatalf("review role must default to AccessPlan & Ephemeral=true, got %+v", rev)
	}

	// zeta falls back when primary model is missing in ready catalog
	zeta := findResolvedRole(t, roles, "zeta")
	if !zeta.Available || !zeta.FallbackUsed || zeta.EffectiveTarget.Model != "gpt-5-codex" {
		t.Fatalf("expected zeta fallback after missing primary model, got %+v", zeta)
	}

	// alpha fails with effort_unsupported
	alpha := findResolvedRole(t, roles, "alpha")
	if alpha.Available || alpha.UnavailableReason != daemon.RoleUnavailableEffortUnsupported {
		t.Fatalf("expected alpha effort_unsupported, got %+v", alpha)
	}

	// broken-harness fails with harness_unavailable
	broken := findResolvedRole(t, roles, "broken-harness")
	if broken.Available || broken.UnavailableReason != daemon.RoleUnavailableHarnessUnavail {
		t.Fatalf("expected broken-harness harness_unavailable, got %+v", broken)
	}

	// ResolveForSpawn error mapping
	if _, err := rm.ResolveForSpawn(ctx, "unknown-role"); !protocol.IsErrorCode(err, protocol.ErrRoleNotFound) {
		t.Fatalf("expected ErrRoleNotFound for unknown role, got %v", err)
	}
	if _, err := rm.ResolveForSpawn(ctx, "plan"); !protocol.IsErrorCode(err, protocol.ErrRoleNotFound) {
		t.Fatalf("expected ErrRoleNotFound for unconfigured builtin role, got %v", err)
	}
	if _, err := rm.ResolveForSpawn(ctx, "alpha"); !protocol.IsErrorCode(err, protocol.ErrRoleUnavailable) {
		t.Fatalf("expected ErrRoleUnavailable for unsupported effort role, got %v", err)
	}
	if _, err := rm.ResolveForSpawn(ctx, "broken-harness"); !protocol.IsErrorCode(err, protocol.ErrRoleUnavailable) {
		t.Fatalf("expected ErrRoleUnavailable for unavailable harness role, got %v", err)
	}
	gotRev, err := rm.ResolveForSpawn(ctx, "REVIEW")
	if err != nil || gotRev.EffectiveTarget.Harness != protocol.HarnessOMP {
		t.Fatalf("expected case-insensitive ResolveForSpawn('REVIEW') -> claude, got %+v err=%v", gotRev, err)
	}
	// Legacy "fast" alias resolves transparently to built-in "task".
	gotLegacyFast, err := rm.ResolveForSpawn(ctx, "fast")
	if err != nil || gotLegacyFast.Name != protocol.BuiltinRoleTask || gotLegacyFast.EffectiveTarget.Model != "gpt-5-mini" {
		t.Fatalf("expected legacy ResolveForSpawn('fast') -> task/gpt-5-mini, got %+v err=%v", gotLegacyFast, err)
	}
}

// -----------------------------------------------------------------------------
// 2. RPCs (roles.list, roles.set, peer.roles), NotifyRolesUpdated & RBAC
// -----------------------------------------------------------------------------

func TestRolesRPCsPersistenceNotificationAndRBAC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	homeDir := t.TempDir()
	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvCodex.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Default: true, Efforts: []string{"low", "medium"}},
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Efforts: []string{"low", "medium", "high"}},
	})

	srv1, cancel1 := startTestServer(t, daemon.Config{
		HomeDir:            homeDir,
		Drivers:            []adapter.Driver{drvCodex},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				When:    "config default fast",
			},
		},
	})
	admin1 := dialLocalRPC(t, ctx, srv1, srv1.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := admin1.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "roles-rpc"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var parent protocol.Session
	if err := admin1.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent", Harness: protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	peerToken := drvCodex.HandleForSession(parent.ID).extraEnv["SKEIN_PEER_TOKEN"]
	peerCli := dialLocalRPC(t, ctx, srv1, peerToken)

	// 1. Initial roles.list (with refresh=true) reflects config.toml default.
	var listRes protocol.RolesListResult
	if err := admin1.Call(ctx, protocol.MethodRolesList, protocol.RolesListParams{Refresh: true}, &listRes); err != nil {
		t.Fatalf("roles.list: %v", err)
	}
	if taskRole := findResolvedRole(t, listRes.Roles, "task"); !taskRole.Configured || !taskRole.Available || taskRole.When != "config default fast" {
		t.Fatalf("unexpected initial task role: %+v", taskRole)
	}

	// 2. Peer connection MUST be rejected on roles.list & roles.set, but ALLOWED on peer.roles.
	for _, method := range []string{protocol.MethodRolesList, protocol.MethodRolesSet} {
		err := peerCli.Call(ctx, method, map[string]any{}, nil)
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeUnauthorized {
			t.Fatalf("peer calling %s: expected CodeUnauthorized, got %v", method, err)
		}
	}
	var peerRolesRes protocol.PeerRolesResult
	if err := peerCli.Call(ctx, protocol.MethodPeerRoles, protocol.PeerRolesParams{}, &peerRolesRes); err != nil {
		t.Fatalf("peer.roles failed: %v", err)
	}
	if len(peerRolesRes.Roles) != 1 || peerRolesRes.Roles[0].Name != "task" {
		t.Fatalf("expected peer.roles to return configured [task], got %+v", peerRolesRes.Roles)
	}

	// 3. roles.set persists to SQLite and pushes NotifyRolesUpdated to admin ONLY (not peer).
	var setRes protocol.RolesSetResult
	if err := admin1.Call(ctx, protocol.MethodRolesSet, protocol.RolesSetParams{
		Roles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "low",
				When:    "persisted fast override",
			},
			"docs": {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-codex",
				Effort:  "medium",
				When:    "documentation updates",
			},
		},
	}, &setRes); err != nil {
		t.Fatalf("roles.set: %v", err)
	}
	notified := admin1.WaitForRolesUpdated(t, 4*time.Second, func(list []protocol.ResolvedModelRole) bool {
		for _, r := range list {
			if r.Name == "docs" && r.Configured && r.Available {
				return true
			}
		}
		return false
	})
	if findResolvedRole(t, notified, "task").When != "persisted fast override" {
		t.Fatalf("unexpected roles.updated task payload: %+v", notified)
	}
	select {
	case unexpected := <-peerCli.rolesCh:
		t.Fatalf("peer connection must NOT receive admin NotifyRolesUpdated broadcast, got %+v", unexpected)
	case <-time.After(150 * time.Millisecond):
	}

	// peer.roles immediately sees updated roles (built-ins first, then custom).
	if err := peerCli.Call(ctx, protocol.MethodPeerRoles, protocol.PeerRolesParams{}, &peerRolesRes); err != nil {
		t.Fatalf("peer.roles after set: %v", err)
	}
	if len(peerRolesRes.Roles) != 2 || peerRolesRes.Roles[0].Name != "task" || peerRolesRes.Roles[1].Name != "docs" {
		t.Fatalf("expected [task, docs] from peer.roles, got %+v", peerRolesRes.Roles)
	}

	// 4. Restart server on same homeDir: SQLite overrides persist over config.toml defaults!
	_ = peerCli.Close()
	_ = admin1.Close()
	cancel1()
	shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = srv1.Shutdown(shCtx)
	shCancel()

	srv2, _ := startTestServer(t, daemon.Config{
		HomeDir:            homeDir,
		Drivers:            []adapter.Driver{drvCodex},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				When:    "stale config default",
			},
		},
	})
	admin2 := dialLocalRPC(t, ctx, srv2, srv2.LocalToken())
	var reloaded protocol.RolesListResult
	if err := admin2.Call(ctx, protocol.MethodRolesList, protocol.RolesListParams{}, &reloaded); err != nil {
		t.Fatalf("roles.list after restart: %v", err)
	}
	if got := findResolvedRole(t, reloaded.Roles, "task"); got.When != "persisted fast override" {
		t.Fatalf("expected persisted SQLite override to win after restart, got %+v", got)
	}
	if got := findResolvedRole(t, reloaded.Roles, "docs"); !got.Configured || !got.Available {
		t.Fatalf("expected custom docs role persisted across restart, got %+v", got)
	}

	// 5. Setting empty map clears all roles (overrides config.toml default cleanly).
	if err := admin2.Call(ctx, protocol.MethodRolesSet, protocol.RolesSetParams{
		Roles: map[string]protocol.ModelRoleConfig{},
	}, &setRes); err != nil {
		t.Fatalf("roles.set empty: %v", err)
	}
	if got := findResolvedRole(t, setRes.Roles, "task"); got.Configured {
		t.Fatalf("expected task unconfigured after empty roles.set, got %+v", got)
	}
}

// -----------------------------------------------------------------------------
// 3. Parallel Fan-out (<1s with wake_cooldown_sec=30) + Zero-TOCTOU Cap (=6)
// -----------------------------------------------------------------------------

func TestRoleSpawnParallelFanoutAndAtomicConcurrencyCap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvCodex.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Default: true, Efforts: []string{"low", "medium"}},
	})

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvCodex},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "low",
				When:    "fast parallel leaf worker",
			},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "fanout"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
		WakeCooldownSec: ptrInt(30), // High cooldown MUST NOT block parallel spawns!
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}

	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Coordinator", Harness: protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	peerToken := drvCodex.HandleForSession(parent.ID).extraEnv["SKEIN_PEER_TOKEN"]
	peerParent := dialLocalRPC(t, ctx, srv, peerToken)

	// 1. Parallel fan-out of 4 ephemeral --role fast subagents MUST finish in <1s.
	drvCodex.SetHoldNewTurns(true)
	start := time.Now()
	const batch = 4
	results := make([]protocol.PeerSpawnResult, batch)
	errs := make([]error, batch)
	var wg sync.WaitGroup
	for i := 0; i < batch; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cli := dialLocalRPC(t, ctx, srv, peerToken)
			errs[idx] = cli.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
				Role:   protocol.BuiltinRoleTask,
				Title:  fmt.Sprintf("FastWorker-%d", idx+1),
				Prompt: fmt.Sprintf("check module %d", idx+1),
			}, &results[idx])
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)
	for i, err := range errs {
		if err != nil {
			t.Fatalf("parallel fan-out #%d failed: %v", i+1, err)
		}
		sess := results[i].Session
		if sess.Role != "task" || !sess.Ephemeral || sess.Model != "gpt-5-mini" || sess.ReasoningEffort != "low" {
			t.Fatalf("unexpected fast child session metadata: %+v", sess)
		}
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected 4 parallel spawns to complete swiftly without cooldown stall, took %v", elapsed)
	}

	// Release first batch and wait for ephemeral auto-sleep to free all 4 slots.
	drvCodex.SetHoldNewTurns(false)
	for _, r := range results {
		if h := drvCodex.HandleForSession(r.Session.ID); h != nil {
			h.ReleaseAllTurns()
		}
	}
	waitForCondition(t, 5*time.Second, "first fan-out batch auto-sleeps and frees slots", func() bool {
		return srv.Orchestrator().LiveSessionCountForTest() == 1 // parent only
	})

	// 2. Zero-TOCTOU concurrent race against maxActiveChildrenPerParent = 6:
	// Fire 10 simultaneous spawns with held turns; EXACTLY 6 MUST succeed and 4 MUST hit ErrPeerRateLimited!
	drvCodex.SetHoldNewTurns(true)
	defer drvCodex.SetHoldNewTurns(false)
	const burst = 10
	burstRes := make([]protocol.PeerSpawnResult, burst)
	burstErr := make([]error, burst)
	var burstWG sync.WaitGroup
	gate := make(chan struct{})
	for i := 0; i < burst; i++ {
		burstWG.Add(1)
		go func(idx int) {
			defer burstWG.Done()
			cli := dialLocalRPC(t, ctx, srv, peerToken)
			<-gate
			burstErr[idx] = cli.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
				Role:   protocol.BuiltinRoleTask,
				Title:  fmt.Sprintf("Burst-%d", idx+1),
				Prompt: fmt.Sprintf("burst task %d", idx+1),
			}, &burstRes[idx])
		}(i)
	}
	close(gate)
	burstWG.Wait()

	var okCount, rateLimited int
	for i, err := range burstErr {
		if err == nil {
			okCount++
		} else if protocol.IsErrorCode(err, protocol.ErrPeerRateLimited) {
			rateLimited++
		} else {
			t.Fatalf("burst #%d returned unexpected error: %v", i+1, err)
		}
	}
	if okCount != 6 || rateLimited != 4 {
		t.Fatalf("Zero-TOCTOU active cap failed: want ok=6 rateLimited=4, got ok=%d rateLimited=%d", okCount, rateLimited)
	}

	// Release burst children -> slots free up and a new spawn via peerParent succeeds.
	drvCodex.SetHoldNewTurns(false)
	for i, err := range burstErr {
		if err == nil {
			if h := drvCodex.HandleForSession(burstRes[i].Session.ID); h != nil {
				h.ReleaseAllTurns()
			}
		}
	}
	waitForCondition(t, 5*time.Second, "burst ephemeral children auto-sleep", func() bool {
		return srv.Orchestrator().LiveSessionCountForTest() == 1
	})
	var after protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRoleTask,
		Title:  "AfterBurst",
		Prompt: "fresh slot",
	}, &after); err != nil {
		t.Fatalf("spawn after slots freed failed: %v", err)
	}
}

// -----------------------------------------------------------------------------
// 4. Ephemeral Telemetry WorkLog Card, Cost Parity, Auto-Sleep & Wait Enrichment
// -----------------------------------------------------------------------------

func TestEphemeralSubagentTelemetryAutoSleepAndWaitEnrichment(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvParent := newPeerTestDriver(protocol.HarnessOMP, true)
	drvParent.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6", Default: true, Efforts: []string{"medium", "high"}},
	})
	drvWorker := newRoleRichDriver(protocol.HarnessCodex)
	drvWorker.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Default: true, Efforts: []string{"low", "medium"}},
	})
	drvWorker.finalReply = "Found 2 issues in internal/foo.go and patched both."
	drvWorker.touchedFile = "internal/foo.go"
	drvWorker.additions = 12
	drvWorker.deletions = 3
	drvWorker.usage = &protocol.TokenUsage{
		InputTokens:  1200,
		OutputTokens: 350,
	}

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvParent, drvWorker},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleDefault: {
				Harness:   protocol.HarnessCodex,
				Model:     "gpt-5-mini",
				Ephemeral: ptrBool(false),
			},
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "low",
				When:    "fast worker",
			},
			protocol.BuiltinRolePlan: {
				Harness: protocol.HarnessOMP,
				Model:   "claude-sonnet-4-6",
				When:    "planner role (ephemeral by default)",
			},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "telemetry"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}

	// Create parent and start a held parent turn so subagent WorkLogEntry attaches to parentTurnID!
	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Lead Agent", Harness: protocol.HarnessOMP,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	hParent := drvParent.HandleForSession(parent.ID)
	hParent.SetHoldTurns(true)
	defer hParent.ReleaseAllTurns()

	var parentTurn struct {
		TurnID string `json:"turn_id"`
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: parent.ID,
		Prompt:    "Delegate check to fast worker",
	}, &parentTurn); err != nil {
		t.Fatalf("parent turn.start: %v", err)
	}

	peerParent := dialLocalRPC(t, ctx, srv, hParent.extraEnv["SKEIN_PEER_TOKEN"])

	// Spawn ephemeral fast worker
	var spawnRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRoleTask,
		Title:  "Patch Foo",
		Prompt: "Inspect and fix internal/foo.go",
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn fast: %v", err)
	}
	childID := spawnRes.Session.ID
	childHandle := drvWorker.HandleForSession(childID)
	if childHandle == nil {
		t.Fatalf("expected live worker handle for %s", childID)
	}

	// Wait via peer.wait (live wait) -> MUST return enriched telemetry in ONE round-trip!
	var waitRes protocol.PeerWaitResult
	if err := peerParent.Call(ctx, protocol.MethodPeerWait, protocol.PeerWaitParams{
		TargetSessionID: childID,
		Until:           "idle",
		TimeoutMS:       10000,
	}, &waitRes); err != nil {
		t.Fatalf("peer.wait live: %v", err)
	}
	if waitRes.TimedOut || waitRes.FinalReply != drvWorker.finalReply {
		t.Fatalf("expected enriched live peer.wait FinalReply=%q, got %+v", drvWorker.finalReply, waitRes)
	}
	if !slices.Contains(waitRes.ChangedFiles, "internal/foo.go") {
		t.Fatalf("expected ChangedFiles to include internal/foo.go, got %v", waitRes.ChangedFiles)
	}
	if waitRes.DurationMs <= 0 || waitRes.TokensPerSec <= 0 || waitRes.Usage == nil || waitRes.Usage.CostUSD <= 0 {
		t.Fatalf("expected positive DurationMs/TokensPerSec/Usage.CostUSD in peer.wait, got %+v", waitRes)
	}

	// Verify ephemeral child auto-slept (SessionStopped + live handle closed).
	waitForCondition(t, 5*time.Second, "ephemeral child auto-sleeps and closes handle", func() bool {
		if !childHandle.closed.Load() {
			return false
		}
		var got protocol.Session
		if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": childID}, &got); err != nil {
			return false
		}
		return got.Status == protocol.SessionStopped && srv.Orchestrator().LiveSessionCountForTest() == 1
	})

	// Second peer.wait on already-stopped ephemeral child STILL returns enriched FinalReply & Usage immediately!
	var waitAfterStop protocol.PeerWaitResult
	if err := peerParent.Call(ctx, protocol.MethodPeerWait, protocol.PeerWaitParams{
		TargetSessionID: childID,
		Until:           "idle",
		TimeoutMS:       5000,
	}, &waitAfterStop); err != nil {
		t.Fatalf("peer.wait after auto-sleep: %v", err)
	}
	if waitAfterStop.TimedOut || waitAfterStop.FinalReply != drvWorker.finalReply || waitAfterStop.Usage == nil || waitAfterStop.Usage.CostUSD <= 0 {
		t.Fatalf("expected enriched already-stopped peer.wait result, got %+v", waitAfterStop)
	}

	// Verify parent received canonical running -> done EventWorkLogEntry(Kind="subagent", Subagent=...)
	var runningWL, doneWL *protocol.WorkLogPayload
	waitForCondition(t, 5*time.Second, "parent receives done subagent worklog", func() bool {
		var rep protocol.ReplayEventsResult
		if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
			SessionID: parent.ID,
			Limit:     200,
		}, &rep); err != nil {
			return false
		}
		runningWL, doneWL = nil, nil
		for _, env := range rep.Events {
			if env.Type != protocol.EventWorkLogEntry {
				continue
			}
			var wl protocol.WorkLogPayload
			if json.Unmarshal(env.Payload, &wl) != nil || wl.EntryID != "peer_spawn_"+childID {
				continue
			}
			cp := wl
			if wl.Status == "running" {
				runningWL = &cp
			} else if wl.Status == "done" {
				doneWL = &cp
			}
		}
		return runningWL != nil && doneWL != nil
	})

	if runningWL.TurnID != parentTurn.TurnID || doneWL.TurnID != parentTurn.TurnID {
		t.Fatalf("expected subagent worklogs bound to parent turn %q, got running=%q done=%q", parentTurn.TurnID, runningWL.TurnID, doneWL.TurnID)
	}
	if doneWL.Kind != "subagent" || doneWL.Subagent == nil {
		t.Fatalf("expected Kind=subagent with Subagent meta, got %+v", doneWL)
	}
	sa := doneWL.Subagent
	if sa.ChildSessionID != childID || sa.Role != "task" || sa.Harness != protocol.HarnessCodex || sa.Model != "gpt-5-mini" || !sa.Ephemeral {
		t.Fatalf("unexpected subagent meta: %+v", sa)
	}
	if sa.FinalReply != drvWorker.finalReply || sa.DurationMs <= 0 || sa.TokensPerSec <= 0 || sa.Usage == nil {
		t.Fatalf("missing telemetry in done subagent worklog: %+v", sa)
	}
	if !slices.Contains(doneWL.FilePaths, "internal/foo.go") || doneWL.Additions != 12 || doneWL.Deletions != 3 {
		t.Fatalf("expected file paths & diff stats in subagent worklog, got files=%v +%d/-%d", doneWL.FilePaths, doneWL.Additions, doneWL.Deletions)
	}

	// Verify Subagent Usage.CostUSD matches usage.summary for child session 100%!
	var usageSum protocol.UsageSummaryResult
	if err := adminCli.Call(ctx, protocol.MethodUsageSummary, protocol.UsageSummaryParams{
		ProjectID: proj.ID,
		Harness:   protocol.HarnessCodex,
		Range:     protocol.UsageRangeAll,
	}, &usageSum); err != nil {
		t.Fatalf("usage.summary: %v", err)
	}
	if usageSum.Totals.CostUSD <= 0 {
		t.Fatalf("expected positive usage.summary cost, got %+v", usageSum.Totals)
	}
	diffCost := sa.Usage.CostUSD - usageSum.Totals.CostUSD
	if diffCost < 0 {
		diffCost = -diffCost
	}
	if diffCost > 1e-9 {
		t.Fatalf("subagent CostUSD (%.8f) must match usage.summary CostUSD (%.8f)", sa.Usage.CostUSD, usageSum.Totals.CostUSD)
	}

	// Verify spawning `--role default` from a parent session STILL defaults to Ephemeral=true
	// (even though `default` has Ephemeral=false as the top-level session preset) and auto-sleeps.
	var defaultRoleSpawn protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRoleDefault,
		Title:  "Default Role Subagent",
		Prompt: "Run focused check via default role",
	}, &defaultRoleSpawn); err != nil {
		t.Fatalf("peer.spawn default role: %v", err)
	}
	if !defaultRoleSpawn.Session.Ephemeral {
		t.Fatalf("expected --role default child spawned from parent to default Ephemeral=true, got %+v", defaultRoleSpawn.Session)
	}
	waitForCondition(t, 5*time.Second, "default-role ephemeral child auto-sleeps", func() bool {
		var s protocol.Session
		if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": defaultRoleSpawn.Session.ID}, &s); err != nil {
			return false
		}
		return s.Status == protocol.SessionStopped && srv.Orchestrator().LiveSessionCountForTest() == 1
	})

	// Verify built-in `plan` role also defaults to Ephemeral=true with AccessPlan and auto-sleeps.
	var planDefaultSpawn protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRolePlan,
		Title:  "Ephemeral Planner",
		Prompt: "Draft ephemeral architecture plan",
	}, &planDefaultSpawn); err != nil {
		t.Fatalf("peer.spawn plan default: %v", err)
	}
	if !planDefaultSpawn.Session.Ephemeral || planDefaultSpawn.Session.AccessMode != protocol.AccessPlan {
		t.Fatalf("expected default plan child Ephemeral=true AccessPlan, got %+v", planDefaultSpawn.Session)
	}
	waitForCondition(t, 5*time.Second, "default plan ephemeral child auto-sleeps", func() bool {
		var s protocol.Session
		if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": planDefaultSpawn.Session.ID}, &s); err != nil {
			return false
		}
		return s.Status == protocol.SessionStopped && srv.Orchestrator().LiveSessionCountForTest() == 1
	})

	// Verify explicit `--keep-open` (Ephemeral=false) does NOT auto-sleep on turn completion.
	var planSpawn protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:      protocol.BuiltinRolePlan,
		Title:     "Persistent Planner",
		Prompt:    "Draft architecture plan",
		Ephemeral: ptrBool(false),
	}, &planSpawn); err != nil {
		t.Fatalf("peer.spawn plan keep-open: %v", err)
	}
	if planSpawn.Session.Ephemeral || planSpawn.Session.AccessMode != protocol.AccessPlan {
		t.Fatalf("expected keep-open plan child Ephemeral=false AccessPlan, got %+v", planSpawn.Session)
	}
	waitForCondition(t, 5*time.Second, "plan child finishes turn", func() bool {
		return !srv.Orchestrator().IsSessionRunning(planSpawn.Session.ID)
	})
	time.Sleep(150 * time.Millisecond)
	var planSess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": planSpawn.Session.ID}, &planSess); err != nil {
		t.Fatalf("session.get plan child: %v", err)
	}
	if planSess.Status == protocol.SessionStopped || drvParent.HandleForSession(planSpawn.Session.ID).closed.Load() {
		t.Fatalf("non-ephemeral plan child MUST NOT auto-sleep after turn completion, status=%s", planSess.Status)
	}
}

// -----------------------------------------------------------------------------
// 5. Approval-Safe Guard: Ephemeral Child Does NOT Auto-Sleep While Waiting Approval
// -----------------------------------------------------------------------------

func TestEphemeralSubagentApprovalSafeNoPrematureAutoSleep(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvParent := newPeerTestDriver(protocol.HarnessOMP, true)
	drvWorker := newRoleRichDriver(protocol.HarnessCodex)
	drvWorker.requireApprove = true
	drvWorker.streamDelay = 10 * time.Millisecond
	drvWorker.finalReply = "approval granted and tests passed"

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvParent, drvWorker},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
			},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "apr-safe"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}
	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent", Harness: protocol.HarnessOMP,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	peerParent := dialLocalRPC(t, ctx, srv, drvParent.HandleForSession(parent.ID).extraEnv["SKEIN_PEER_TOKEN"])

	var spawnRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRoleTask,
		Title:  "Needs Approval",
		Prompt: "run test command",
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn: %v", err)
	}
	childID := spawnRes.Session.ID
	childHandle := drvWorker.HandleForSession(childID)

	// Wait until child enters waiting_approval.
	var pending []protocol.ApprovalRequest
	waitForCondition(t, 5*time.Second, "ephemeral child requests approval", func() bool {
		if err := adminCli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: childID}, &pending); err != nil {
			return false
		}
		return len(pending) == 1
	})

	// Hold briefly to verify child is NOT auto-slept while waiting for approval.
	time.Sleep(180 * time.Millisecond)
	if childHandle.closed.Load() {
		t.Fatalf("ephemeral child handle was prematurely closed while waiting for approval")
	}
	var childSess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": childID}, &childSess); err != nil {
		t.Fatalf("session.get child: %v", err)
	}
	if childSess.Status != protocol.SessionWaitingApproval {
		t.Fatalf("expected child status waiting_approval, got %s", childSess.Status)
	}

	// Approve -> turn finishes -> child auto-sleeps cleanly.
	var aprRes protocol.ApprovalResolution
	if err := adminCli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: pending[0].ApprovalID,
		SessionID:  childID,
		Decision:   protocol.DecisionApproveOnce,
	}, &aprRes); err != nil {
		t.Fatalf("approval.respond: %v", err)
	}

	waitForCondition(t, 5*time.Second, "ephemeral child auto-sleeps after approval and completion", func() bool {
		if !childHandle.closed.Load() {
			return false
		}
		var got protocol.Session
		if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": childID}, &got); err != nil {
			return false
		}
		return got.Status == protocol.SessionStopped && srv.Orchestrator().LiveSessionCountForTest() == 1
	})
}

// -----------------------------------------------------------------------------
// 6. Parent Cascade Teardown (CancelTurn, CloseSession, Sleep, Archive, Delete)
// -----------------------------------------------------------------------------

func TestParentCascadeTeardownEphemeralChildren(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {Harness: protocol.HarnessCodex},
			protocol.BuiltinRolePlan: {Harness: protocol.HarnessCodex, Ephemeral: ptrBool(false)},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "cascade"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}

	// Helper to spawn a held ephemeral child for parent.
	spawnHeldChild := func(peerCli *testRPCClient, role, title string) (string, *peerTestHandle) {
		t.Helper()
		drv.SetHoldNewTurns(true)
		defer drv.SetHoldNewTurns(false)
		var res protocol.PeerSpawnResult
		if err := peerCli.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
			Role:   role,
			Title:  title,
			Prompt: "long running subtask",
		}, &res); err != nil {
			t.Fatalf("peer.spawn %s: %v", title, err)
		}
		h := drv.HandleForSession(res.Session.ID)
		if h == nil {
			t.Fatalf("missing handle for %s", res.Session.ID)
		}
		return res.Session.ID, h
	}

	assertChildFailedWorkLog := func(parentID, childID, wantReason string) {
		t.Helper()
		waitForCondition(t, 4*time.Second, fmt.Sprintf("parent %s has failed worklog for %s (%s)", parentID, childID, wantReason), func() bool {
			var rep protocol.ReplayEventsResult
			if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
				SessionID: parentID, Limit: 200,
			}, &rep); err != nil {
				return false
			}
			for _, env := range rep.Events {
				if env.Type != protocol.EventWorkLogEntry {
					continue
				}
				var wl protocol.WorkLogPayload
				if json.Unmarshal(env.Payload, &wl) != nil {
					continue
				}
				if wl.EntryID == "peer_spawn_"+childID && wl.Status == "failed" && strings.Contains(wl.Summary, wantReason) {
					return true
				}
			}
			return false
		})
	}

	// A. CancelTurn cascades to active ephemeral children (NOT non-ephemeral children).
	var pCancel protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent-Cancel", Harness: protocol.HarnessCodex,
	}, &pCancel); err != nil {
		t.Fatalf("create pCancel: %v", err)
	}
	hPCancel := drv.HandleForSession(pCancel.ID)
	hPCancel.SetHoldTurns(true)
	var turnRes struct{ TurnID string `json:"turn_id"` }
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: pCancel.ID, Prompt: "parent work",
	}, &turnRes); err != nil {
		t.Fatalf("turn.start pCancel: %v", err)
	}
	peerCancel := dialLocalRPC(t, ctx, srv, hPCancel.extraEnv["SKEIN_PEER_TOKEN"])

	eph1, hEph1 := spawnHeldChild(peerCancel, "task", "Eph-1")
	eph2, hEph2 := spawnHeldChild(peerCancel, "task", "Eph-2")
	persID, hPers := spawnHeldChild(peerCancel, "plan", "Persistent-Plan")
	defer hPers.ReleaseAllTurns()

	if err := adminCli.Call(ctx, protocol.MethodTurnCancel, map[string]any{
		"session_id": pCancel.ID,
		"turn_id":    turnRes.TurnID,
	}, nil); err != nil {
		t.Fatalf("turn.cancel parent: %v", err)
	}

	for _, pair := range []struct {
		id string
		h  *peerTestHandle
	}{{eph1, hEph1}, {eph2, hEph2}} {
		if !pair.h.closed.Load() {
			t.Fatalf("ephemeral child %s handle was not closed on parent CancelTurn", pair.id)
		}
		var s protocol.Session
		if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": pair.id}, &s); err != nil {
			t.Fatalf("session.get %s: %v", pair.id, err)
		}
		if s.Status != protocol.SessionStopped {
			t.Fatalf("expected ephemeral child %s SessionStopped after parent cancel, got %s", pair.id, s.Status)
		}
		assertChildFailedWorkLog(pCancel.ID, pair.id, "parent_cancelled")
	}
	if hPers.closed.Load() {
		t.Fatalf("non-ephemeral child %s MUST NOT be torn down by parent CancelTurn", persID)
	}
	hPers.ReleaseAllTurns()
	_ = srv.Orchestrator().CloseSession(persID)

	// B. CloseSession cascades to active ephemeral child.
	ephClose, hEphClose := spawnHeldChild(peerCancel, "task", "Eph-Close")
	if err := srv.Orchestrator().CloseSession(pCancel.ID); err != nil {
		t.Fatalf("CloseSession parent: %v", err)
	}
	if !hEphClose.closed.Load() {
		t.Fatalf("ephemeral child %s was not closed on parent CloseSession", ephClose)
	}
	assertChildFailedWorkLog(pCancel.ID, ephClose, "parent_closed")

	// C. SleepSession cascades to active ephemeral child.
	var pSleep protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent-Sleep", Harness: protocol.HarnessCodex,
	}, &pSleep); err != nil {
		t.Fatalf("create pSleep: %v", err)
	}
	peerSleep := dialLocalRPC(t, ctx, srv, drv.HandleForSession(pSleep.ID).extraEnv["SKEIN_PEER_TOKEN"])
	ephSleep, hEphSleep := spawnHeldChild(peerSleep, "task", "Eph-Sleep")
	if err := adminCli.Call(ctx, protocol.MethodSessionSleep, map[string]any{"session_id": pSleep.ID}, nil); err != nil {
		t.Fatalf("session.sleep parent: %v", err)
	}
	if !hEphSleep.closed.Load() {
		t.Fatalf("ephemeral child %s was not closed on parent SleepSession", ephSleep)
	}
	assertChildFailedWorkLog(pSleep.ID, ephSleep, "parent_slept")

	// D. ArchiveSession(archived=true) cascades to active ephemeral child.
	var pArch protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent-Archive", Harness: protocol.HarnessCodex,
	}, &pArch); err != nil {
		t.Fatalf("create pArch: %v", err)
	}
	peerArch := dialLocalRPC(t, ctx, srv, drv.HandleForSession(pArch.ID).extraEnv["SKEIN_PEER_TOKEN"])
	ephArch, hEphArch := spawnHeldChild(peerArch, "task", "Eph-Archive")
	if err := adminCli.Call(ctx, protocol.MethodSessionArchive, map[string]any{"session_id": pArch.ID, "archived": true}, nil); err != nil {
		t.Fatalf("session.archive parent: %v", err)
	}
	if !hEphArch.closed.Load() {
		t.Fatalf("ephemeral child %s was not closed on parent ArchiveSession", ephArch)
	}
	assertChildFailedWorkLog(pArch.ID, ephArch, "parent_archived")

	// E. DeleteSession cascades to active ephemeral child (zero leaked handles).
	var pDel protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent-Delete", Harness: protocol.HarnessCodex,
	}, &pDel); err != nil {
		t.Fatalf("create pDel: %v", err)
	}
	peerDel := dialLocalRPC(t, ctx, srv, drv.HandleForSession(pDel.ID).extraEnv["SKEIN_PEER_TOKEN"])
	ephDel, hEphDel := spawnHeldChild(peerDel, "task", "Eph-Delete")
	if err := adminCli.Call(ctx, protocol.MethodSessionDelete, map[string]any{"session_id": pDel.ID}, nil); err != nil {
		t.Fatalf("session.delete parent: %v", err)
	}
	if !hEphDel.closed.Load() {
		t.Fatalf("ephemeral child %s was not closed on parent DeleteSession", ephDel)
	}
	if gotLive := srv.Orchestrator().LiveSessionCountForTest(); gotLive != 0 {
		t.Fatalf("expected 0 leaked live handles after all parent teardowns, got %d", gotLive)
	}
}

// -----------------------------------------------------------------------------
// 7. Leaf-Worker Token/Memory Hygiene, <skein_roles> Injection & Anti-Recursion
// -----------------------------------------------------------------------------

func TestLeafWorkerTokenHygieneMemoryIsolationRolesXMLAndAntiRecursion(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	drv.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Default: true, Efforts: []string{"low", "medium"}},
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Efforts: []string{"medium", "high"}},
	})

	// Part A: Zero <skein_roles> overhead when only `default` (or no roles) is configured.
	{
		srvEmpty, _ := startTestServer(t, daemon.Config{
			Drivers:            []adapter.Driver{drv},
			SkipCatalogPrewarm: true,
			ModelRoles: map[string]protocol.ModelRoleConfig{
				protocol.BuiltinRoleDefault: {Harness: protocol.HarnessCodex, Model: "gpt-5-codex"},
			},
		})
		adm := dialLocalRPC(t, ctx, srvEmpty, srvEmpty.LocalToken())
		repo := initGitRepo(t)
		var proj daemon.ProjectOpenResult
		if err := adm.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "no-roles"}, &proj); err != nil {
			t.Fatalf("project.open: %v", err)
		}
		var pol protocol.PeerPolicySetResult
		if err := adm.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
			ProjectID: proj.ID, Policy: ptrMode(protocol.PeerPolicyAutoCollaborate),
		}, &pol); err != nil {
			t.Fatalf("peer.policy.set: %v", err)
		}
		var sess protocol.Session
		if err := adm.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
			ProjectID: proj.ID, Title: "Solo", Harness: protocol.HarnessCodex,
		}, &sess); err != nil {
			t.Fatalf("session.create: %v", err)
		}
		if err := adm.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
			SessionID: sess.ID, Prompt: "hello",
		}, nil); err != nil {
			t.Fatalf("turn.start: %v", err)
		}
		hSolo := drv.HandleForSession(sess.ID)
		waitForCondition(t, 3*time.Second, "solo turn received", func() bool { return len(hSolo.TurnRequests()) >= 1 })
		joined := ""
		for _, a := range hSolo.TurnRequests()[0].Attachments {
			joined += a.Content + "\n"
		}
		if !strings.Contains(joined, "<skein_peer_tools") {
			t.Fatalf("expected <skein_peer_tools> on solo turn 1, got %q", joined)
		}
		if strings.Contains(joined, "<skein_roles") {
			t.Fatalf("expected ZERO <skein_roles> injection when only default role is configured, got %q", joined)
		}
	}

	// Part B: Configured roles + project memory + working siblings vs ephemeral leaf worker.
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleDefault: {Harness: protocol.HarnessCodex, Model: "gpt-5-codex"},
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "low",
				When:    "Quick searches & boilerplate edits",
			},
			protocol.BuiltinRoleReview: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-codex",
				Effort:  "high",
				When:    "Read-only bug & security review",
			},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "hygiene"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var pol protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &pol); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}

	// Seed a project memory entry.
	var mem protocol.MemoryRecord
	if err := adminCli.Call(ctx, protocol.MethodMemoryUpsert, protocol.MemoryUpsertParams{
		ProjectID: proj.ID,
		Scope:     "project",
		Key:       "architecture.rule",
		Content:   "Never introduce WebView or telemetry anywhere in skein.",
	}, &mem); err != nil {
		t.Fatalf("memory.upsert: %v", err)
	}

	// Create parent and an unrelated regular sibling session.
	var parent, sibling protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent", Harness: protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Sibling", Harness: protocol.HarnessCodex,
	}, &sibling); err != nil {
		t.Fatalf("create sibling: %v", err)
	}

	// Parent Turn 1 receives <skein_peer_tools> + <skein_project_memories> and ZERO automatic <skein_roles>!
	// (Roles are invoked explicitly by the user via `@role`, never auto-promoted on Turn 1.)
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: parent.ID, Prompt: "plan work",
	}, nil); err != nil {
		t.Fatalf("parent turn.start: %v", err)
	}
	hParent := drv.HandleForSession(parent.ID)
	waitForCondition(t, 4*time.Second, "parent turn completes", func() bool {
		return len(hParent.TurnRequests()) >= 1 && !srv.Orchestrator().IsSessionRunning(parent.ID)
	})

	var parentPeerAtt, parentMemAtt string
	for _, att := range hParent.TurnRequests()[0].Attachments {
		if att.Kind == "peer_awareness" {
			parentPeerAtt += att.Content
		}
		if att.Kind == "memory" {
			parentMemAtt += att.Content
		}
	}
	if !strings.Contains(parentMemAtt, "Never introduce WebView") {
		t.Fatalf("expected parent to receive project memories preamble, got %q", parentMemAtt)
	}
	if !strings.Contains(parentPeerAtt, "<skein_peer_tools") {
		t.Fatalf("expected parent Turn 1 to preserve <skein_peer_tools>, got %q", parentPeerAtt)
	}
	if strings.Contains(parentPeerAtt, "<skein_roles") {
		t.Fatalf("expected ZERO automatic <skein_roles> promotion on ordinary Turn 1, got %q", parentPeerAtt)
	}

	// Updating roles mid-session MUST NOT auto-inject <skein_roles> on subsequent ordinary turns either.
	var updatedRoles protocol.RolesSetResult
	if err := adminCli.Call(ctx, protocol.MethodRolesSet, protocol.RolesSetParams{
		Roles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleDefault: {Harness: protocol.HarnessCodex, Model: "gpt-5-codex"},
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "medium",
				When:    "Updated task worker",
			},
			protocol.BuiltinRoleReview: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-codex",
				Effort:  "high",
				When:    "Read-only review",
			},
		},
	}, &updatedRoles); err != nil {
		t.Fatalf("roles.set update: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: parent.ID, Prompt: "continue normal discussion",
	}, nil); err != nil {
		t.Fatalf("parent turn.start #2: %v", err)
	}
	waitForCondition(t, 4*time.Second, "parent turn #2 completes", func() bool {
		return len(hParent.TurnRequests()) >= 2 && !srv.Orchestrator().IsSessionRunning(parent.ID)
	})
	for _, att := range hParent.TurnRequests()[1].Attachments {
		if strings.Contains(att.Content, "<skein_roles") {
			t.Fatalf("expected ZERO mid-session <skein_roles> auto-injection after roles.set, got %+v", att)
		}
	}

	// Hold turns so ephemeral child stays alive while we test sibling visibility and anti-recursion.
	peerParent := dialLocalRPC(t, ctx, srv, hParent.extraEnv["SKEIN_PEER_TOKEN"])
	drv.SetHoldNewTurns(true)
	var childSpawn protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRoleTask,
		Title:  "EphemeralLeaf",
		Prompt: "count lines in README.md",
	}, &childSpawn); err != nil {
		t.Fatalf("peer.spawn fast leaf: %v", err)
	}
	drv.SetHoldNewTurns(false)
	hChild := drv.HandleForSession(childSpawn.Session.ID)
	defer hChild.ReleaseAllTurns()

	// 1. Ephemeral leaf worker MUST NOT receive <skein_peer_tools>, <skein_roles>, <skein_workspace_peers>, or <skein_project_memories>!
	waitForCondition(t, 3*time.Second, "leaf worker turn dispatched", func() bool { return len(hChild.TurnRequests()) >= 1 })
	leafReq := hChild.TurnRequests()[0]
	for _, att := range leafReq.Attachments {
		if att.Kind == "peer_awareness" || att.Kind == "memory" ||
			strings.Contains(att.Content, "<skein_peer_tools") ||
			strings.Contains(att.Content, "<skein_roles") ||
			strings.Contains(att.Content, "<skein_workspace_peers") ||
			strings.Contains(att.Content, "<skein_project_memories") {
			t.Fatalf("ephemeral leaf worker received forbidden preamble attachment: %+v", att)
		}
	}
	if strings.Contains(leafReq.Prompt, "<reply_hint>") {
		t.Fatalf("ephemeral leaf worker prompt must not include interactive <reply_hint>: %q", leafReq.Prompt)
	}

	// 2. Unrelated working sibling MUST NOT see the ephemeral worker inside <skein_workspace_peers>!
	srv.PeerPresence().Sync(ctx)
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: sibling.ID, Prompt: "inspect workspace",
	}, nil); err != nil {
		t.Fatalf("sibling turn.start: %v", err)
	}
	hSib := drv.HandleForSession(sibling.ID)
	waitForCondition(t, 3*time.Second, "sibling turn received", func() bool { return len(hSib.TurnRequests()) >= 1 })
	for _, att := range hSib.TurnRequests()[0].Attachments {
		if strings.Contains(att.Content, childSpawn.Session.ID) || strings.Contains(att.Content, "EphemeralLeaf") {
			t.Fatalf("ephemeral worker leaked into unrelated sibling's <skein_workspace_peers>: %s", att.Content)
		}
	}

	// 3. Leaf worker anti-recursion: ephemeral child CANNOT recursively call peer.spawn!
	peerChild := dialLocalRPC(t, ctx, srv, hChild.extraEnv["SKEIN_PEER_TOKEN"])
	var grandChild protocol.PeerSpawnResult
	if err := peerChild.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role: protocol.BuiltinRoleTask,
	}, &grandChild); !protocol.IsErrorCode(err, protocol.ErrPeerHopLimitExceeded) {
		t.Fatalf("expected ErrPeerHopLimitExceeded when ephemeral leaf worker spawns grandchild, got %v", err)
	}

	// 4. Explicit LeafWorker=true on non-ephemeral child ALSO blocks recursive spawning.
	var explicitLeaf protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness:    protocol.HarnessCodex,
		Title:      "ExplicitLeaf",
		Ephemeral:  ptrBool(false),
		LeafWorker: ptrBool(true),
	}, &explicitLeaf); err != nil {
		t.Fatalf("spawn explicit leaf worker: %v", err)
	}
	peerExpLeaf := dialLocalRPC(t, ctx, srv, drv.HandleForSession(explicitLeaf.Session.ID).extraEnv["SKEIN_PEER_TOKEN"])
	if err := peerExpLeaf.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Harness: protocol.HarnessCodex,
	}, &grandChild); !protocol.IsErrorCode(err, protocol.ErrPeerHopLimitExceeded) {
		t.Fatalf("expected ErrPeerHopLimitExceeded for LeafWorker=true child, got %v", err)
	}
}

// -----------------------------------------------------------------------------
// 8. SetHarness Preserves LastTurnHarness & BuildContextHandoff Formats Subagents
// -----------------------------------------------------------------------------

func TestSetHarnessPreservesLastTurnHarnessAndHandoffFormatsSubagent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvCodex := newPeerTestDriver(protocol.HarnessCodex, true)
	drvClaude := newPeerTestDriver(protocol.HarnessOMP, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvCodex, drvClaude},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "handoff-subagent"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "CrossHarness", Harness: protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Execute Turn 1 on codex -> LastTurnHarness becomes codex.
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: sess.ID, Prompt: "first turn on codex",
	}, nil); err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	waitForCondition(t, 4*time.Second, "turn 1 completes", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sess.ID)
	})
	var afterT1 protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": sess.ID}, &afterT1); err != nil {
		t.Fatalf("session.get after T1: %v", err)
	}
	if afterT1.LastTurnHarness != protocol.HarnessCodex {
		t.Fatalf("expected LastTurnHarness=codex after Turn 1, got %q", afterT1.LastTurnHarness)
	}

	// Append running -> done subagent WorkLogEntry (with 6 files & long final reply) on this session.
	st := srv.Store()
	if _, err := st.AppendEvent(ctx, sess.ID, "turn_1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "peer_spawn_child_1",
		TurnID:  "turn_1",
		Kind:    "subagent",
		Title:   "Audit Auth Middleware",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child_1",
			Role:           "review",
			Harness:        protocol.HarnessCodex,
			Model:          "gpt-5-mini",
			Ephemeral:      true,
		},
	}); err != nil {
		t.Fatalf("append running subagent worklog: %v", err)
	}
	longReply := "Confirmed token validation fails closed on empty bearer header and verified unit coverage across handlers. " + strings.Repeat("extra detail ", 30)
	if _, err := st.AppendEvent(ctx, sess.ID, "turn_1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID:   "peer_spawn_child_1",
		TurnID:    "turn_1",
		Kind:      "subagent",
		Title:     "Audit Auth Middleware",
		Status:    "done",
		FilePaths: []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go"},
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child_1",
			Role:           "review",
			Harness:        protocol.HarnessCodex,
			Model:          "gpt-5-mini",
			Ephemeral:      true,
			FinalReply:     longReply,
		},
	}); err != nil {
		t.Fatalf("append done subagent worklog: %v", err)
	}

	// BuildContextHandoff MUST include deduplicated compact [subagent] line bounded by handoffCompactMaxRunes.
	pkt, err := daemon.BuildContextHandoff(ctx, st, daemon.HandoffBuildOptions{
		SourceSessionID: sess.ID,
		SourceHarness:   protocol.HarnessCodex,
		TargetHarness:   protocol.HarnessOMP,
		Mode:            daemon.HandoffModeFull,
	})
	if err != nil {
		t.Fatalf("BuildContextHandoff: %v", err)
	}
	if count := strings.Count(pkt.PromptText, "[subagent]"); count != 1 {
		t.Fatalf("expected exactly 1 deduplicated [subagent] line in handoff, got %d:\n%s", count, pkt.PromptText)
	}
	if !strings.Contains(pkt.PromptText, "[subagent] review (codex/gpt-5-mini): Audit Auth Middleware -> Confirmed token validation") {
		t.Fatalf("missing expected compact subagent line in handoff:\n%s", pkt.PromptText)
	}
	for _, line := range strings.Split(pkt.PromptText, "\n") {
		if strings.HasPrefix(line, "[subagent] ") {
			body := strings.TrimPrefix(line, "[subagent] ")
			if len([]rune(body)) > 240 {
				t.Fatalf("subagent handoff summary exceeded 240 runes (%d): %s", len([]rune(body)), line)
			}
		}
	}
	for _, wantFile := range []string{"a.go", "f.go"} {
		if !slices.Contains(pkt.ChangedFiles, wantFile) {
			t.Fatalf("expected subagent file %q in handoff ChangedFiles, got %v", wantFile, pkt.ChangedFiles)
		}
	}

	// Switch harness to omp via session.set_harness: LastTurnHarness MUST remain codex until an omp turn executes!
	var switched protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessOMP,
	}, &switched); err != nil {
		t.Fatalf("session.set_harness: %v", err)
	}
	if switched.Harness != protocol.HarnessOMP {
		t.Fatalf("expected Harness=omp after set_harness, got %q", switched.Harness)
	}
	if switched.LastTurnHarness != protocol.HarnessCodex {
		t.Fatalf("SetHarness must preserve LastTurnHarness=codex until next turn executes, got %q", switched.LastTurnHarness)
	}
	var fetchedSwitched protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": sess.ID}, &fetchedSwitched); err != nil {
		t.Fatalf("session.get after set_harness: %v", err)
	}
	if fetchedSwitched.LastTurnHarness != protocol.HarnessCodex {
		t.Fatalf("stored LastTurnHarness must remain codex after set_harness, got %q", fetchedSwitched.LastTurnHarness)
	}

	// Execute Turn 2 on claude -> LastTurnHarness updates to claude.
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: sess.ID, Prompt: "second turn on claude",
	}, nil); err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	waitForCondition(t, 4*time.Second, "turn 2 completes", func() bool {
		return !srv.Orchestrator().IsSessionRunning(sess.ID)
	})
	var afterT2 protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": sess.ID}, &afterT2); err != nil {
		t.Fatalf("session.get after T2: %v", err)
	}
	if afterT2.LastTurnHarness != protocol.HarnessOMP {
		t.Fatalf("expected LastTurnHarness=claude after Turn 2 on claude, got %q", afterT2.LastTurnHarness)
	}
}

// -----------------------------------------------------------------------------
// 9. H1 Regression: Non-recoverable EventSessionError Clears activeTurn & Auto-Sleeps
// -----------------------------------------------------------------------------

func TestEphemeralFatalSessionErrorClearsActiveTurnAndAutoSleeps(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvParent := newPeerTestDriver(protocol.HarnessOMP, true)
	drvCrash := newRoleRichDriver(protocol.HarnessCodex)
	drvCrash.streamDelay = 10 * time.Millisecond
	drvCrash.emitFatalError = "worker process crashed fatally"

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvParent, drvCrash},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {Harness: protocol.HarnessCodex},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "h1-fatal"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}
	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent", Harness: protocol.HarnessOMP,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	peerParent := dialLocalRPC(t, ctx, srv, drvParent.HandleForSession(parent.ID).extraEnv["SKEIN_PEER_TOKEN"])

	var spawnRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRoleTask,
		Title:  "CrashingWorker",
		Prompt: "trigger fatal session error",
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn: %v", err)
	}
	childID := spawnRes.Session.ID
	childHandle := drvCrash.HandleForSession(childID)
	if childHandle == nil {
		t.Fatalf("expected worker handle for %s", childID)
	}

	// Non-recoverable EventSessionError MUST clear activeTurn, auto-sleep & close child handle,
	// transition child to SessionStopped, and release both live handle and spawn slot.
	waitForCondition(t, 5*time.Second, "fatal ephemeral child auto-sleeps with zero leaked handle", func() bool {
		if !childHandle.closed.Load() {
			return false
		}
		if srv.Orchestrator().IsSessionRunning(childID) {
			return false
		}
		if srv.Orchestrator().LiveSessionCountForTest() != 1 {
			return false
		}
		var s protocol.Session
		if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": childID}, &s); err != nil {
			return false
		}
		return s.Status == protocol.SessionStopped
	})

	// Parent MUST receive terminal failed subagent WorkLogEntry with fatal error message.
	waitForCondition(t, 4*time.Second, "parent receives failed subagent worklog", func() bool {
		var rep protocol.ReplayEventsResult
		if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
			SessionID: parent.ID, Limit: 200,
		}, &rep); err != nil {
			return false
		}
		for _, env := range rep.Events {
			if env.Type != protocol.EventWorkLogEntry {
				continue
			}
			var wl protocol.WorkLogPayload
			if json.Unmarshal(env.Payload, &wl) != nil {
				continue
			}
			if wl.EntryID == "peer_spawn_"+childID && wl.Status == "failed" && strings.Contains(wl.Summary, "crashed fatally") {
				return true
			}
		}
		return false
	})
}

// -----------------------------------------------------------------------------
// 10. H3 Regression: Atomic AutoSleepEphemeralIfIdle (No TOCTOU, Absent=false)
// -----------------------------------------------------------------------------

func TestEphemeralAutoSleepIfIdleAtomicNoTOCTOU(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "h3-atomic"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// Absent session MUST return false for both CanAutoSleepEphemeralSession & AutoSleepEphemeralIfIdle.
	if srv.Orchestrator().CanAutoSleepEphemeralSession("sess_missing_404") {
		t.Fatalf("expected CanAutoSleepEphemeralSession=false for absent session")
	}
	if srv.Orchestrator().AutoSleepEphemeralIfIdle(ctx, "sess_missing_404") {
		t.Fatalf("expected AutoSleepEphemeralIfIdle=false for absent session")
	}

	// Create an ephemeral session directly and hold a turn on it.
	var eph protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "DirectEphemeral",
		Harness:   protocol.HarnessCodex,
		Ephemeral: true,
	}, &eph); err != nil {
		t.Fatalf("create ephemeral: %v", err)
	}
	hEph := drv.HandleForSession(eph.ID)
	hEph.SetHoldTurns(true)

	if err := adminCli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: eph.ID,
		Prompt:    "active turn",
	}, nil); err != nil {
		t.Fatalf("turn.start: %v", err)
	}
	// While turn is active, AutoSleepEphemeralIfIdle MUST refuse to evict/close!
	if srv.Orchestrator().AutoSleepEphemeralIfIdle(ctx, eph.ID) {
		t.Fatalf("AutoSleepEphemeralIfIdle MUST return false while turn is active")
	}
	if hEph.closed.Load() {
		t.Fatalf("active ephemeral handle must not be closed")
	}

	// Enqueue a follow-up turn too; release active turn only after verifying queued guard.
	var qRes protocol.QueueTurnResult
	if err := adminCli.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
		SessionID: eph.ID,
		Prompt:    "queued follow-up",
	}, &qRes); err != nil {
		t.Fatalf("turn.queue: %v", err)
	}
	if srv.Orchestrator().AutoSleepEphemeralIfIdle(ctx, eph.ID) {
		t.Fatalf("AutoSleepEphemeralIfIdle MUST return false when queued turns exist")
	}

	// Release both turns so session becomes truly idle.
	hEph.SetHoldTurns(false)
	hEph.ReleaseAllTurns()
	waitForCondition(t, 5*time.Second, "ephemeral session finishes active + queued turns", func() bool {
		return len(hEph.TurnRequests()) >= 2 && !srv.Orchestrator().IsSessionRunning(eph.ID)
	})

	// Race 8 concurrent AutoSleepEphemeralIfIdle calls: EXACTLY ONE must win and return true!
	const callers = 8
	var wins atomic.Int32
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			if srv.Orchestrator().AutoSleepEphemeralIfIdle(ctx, eph.ID) {
				wins.Add(1)
			}
		}()
	}
	close(gate)
	wg.Wait()

	if wins.Load() != 1 {
		t.Fatalf("expected exactly 1 atomic AutoSleepEphemeralIfIdle winner, got %d", wins.Load())
	}
	if !hEph.closed.Load() {
		t.Fatalf("expected winning AutoSleepEphemeralIfIdle to close handle")
	}
	// Repeated call after eviction MUST return false (zero redundant DB writes/events).
	var repBefore protocol.ReplayEventsResult
	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: eph.ID, Limit: 200,
	}, &repBefore); err != nil {
		t.Fatalf("replay before: %v", err)
	}
	if srv.Orchestrator().AutoSleepEphemeralIfIdle(ctx, eph.ID) {
		t.Fatalf("second AutoSleepEphemeralIfIdle after eviction MUST return false")
	}
	if srv.Orchestrator().CanAutoSleepEphemeralSession(eph.ID) {
		t.Fatalf("CanAutoSleepEphemeralSession after eviction MUST return false")
	}
	var repAfter protocol.ReplayEventsResult
	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: eph.ID, Limit: 200,
	}, &repAfter); err != nil {
		t.Fatalf("replay after: %v", err)
	}
	if len(repAfter.Events) != len(repBefore.Events) {
		t.Fatalf("redundant AutoSleepEphemeralIfIdle emitted extra events: %d -> %d", len(repBefore.Events), len(repAfter.Events))
	}
}

// -----------------------------------------------------------------------------
// 11. H2 Regression: CloseSessionsInWorktree Same-Worktree & Cross-Worktree Ephemeral Teardown
// -----------------------------------------------------------------------------

func TestEphemeralCloseSessionsInWorktreeNotifiesWatchersAndCrossWorktreeParent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {Harness: protocol.HarnessCodex},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "h2-worktree"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}

	// Case A: Cross-worktree ephemeral child (child on isolated worktree, parent on main worktree).
	var parentMain protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "MainParent", Harness: protocol.HarnessCodex,
	}, &parentMain); err != nil {
		t.Fatalf("create parentMain: %v", err)
	}
	peerMain := dialLocalRPC(t, ctx, srv, drv.HandleForSession(parentMain.ID).extraEnv["SKEIN_PEER_TOKEN"])

	drv.SetHoldNewTurns(true)
	var isoChild protocol.PeerSpawnResult
	if err := peerMain.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:           protocol.BuiltinRoleTask,
		Title:          "IsolatedEphemeral",
		Prompt:         "work in isolated worktree",
		CreateWorktree: true,
	}, &isoChild); err != nil {
		t.Fatalf("spawn isolated ephemeral child: %v", err)
	}
	drv.SetHoldNewTurns(false)
	hIso := drv.HandleForSession(isoChild.Session.ID)
	wtIsoPath := isoChild.Session.SourceContext.WorktreePath
	if wtIsoPath == "" {
		t.Fatalf("expected isolated worktree path on spawned child")
	}

	// Closing ONLY the child's isolated worktree MUST close child, transition it to SessionStopped,
	// unblock its watcher, AND emit a terminal "failed" WorkLogEntry onto the still-live main parent!
	if err := srv.Orchestrator().CloseSessionsInWorktree(ctx, wtIsoPath); err != nil {
		t.Fatalf("CloseSessionsInWorktree(isolated): %v", err)
	}
	if !hIso.closed.Load() {
		t.Fatalf("isolated ephemeral child handle was not closed")
	}
	if drv.HandleForSession(parentMain.ID).closed.Load() {
		t.Fatalf("main worktree parent MUST remain open when isolated child worktree closes")
	}
	var isoGot protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": isoChild.Session.ID}, &isoGot); err != nil {
		t.Fatalf("session.get isoChild: %v", err)
	}
	if isoGot.Status != protocol.SessionStopped {
		t.Fatalf("expected isolated ephemeral child SessionStopped, got %s", isoGot.Status)
	}
	waitForCondition(t, 4*time.Second, "live parent receives failed worklog for closed cross-worktree ephemeral child", func() bool {
		var rep protocol.ReplayEventsResult
		if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
			SessionID: parentMain.ID, Limit: 200,
		}, &rep); err != nil {
			return false
		}
		for _, env := range rep.Events {
			if env.Type != protocol.EventWorkLogEntry {
				continue
			}
			var wl protocol.WorkLogPayload
			if json.Unmarshal(env.Payload, &wl) != nil {
				continue
			}
			if wl.EntryID == "peer_spawn_"+isoChild.Session.ID && wl.Status == "failed" && strings.Contains(wl.Summary, "parent_closed") {
				return true
			}
		}
		return false
	})

	// Case B: Same-worktree parent + ephemeral child both on main repo worktree.
	drv.SetHoldNewTurns(true)
	var sameChild protocol.PeerSpawnResult
	if err := peerMain.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRoleTask,
		Title:  "SameWorktreeEphemeral",
		Prompt: "work in main worktree",
	}, &sameChild); err != nil {
		t.Fatalf("spawn same-worktree ephemeral child: %v", err)
	}
	drv.SetHoldNewTurns(false)
	hSame := drv.HandleForSession(sameChild.Session.ID)

	if err := srv.Orchestrator().CloseSessionsInWorktree(ctx, repo); err != nil {
		t.Fatalf("CloseSessionsInWorktree(main): %v", err)
	}
	if !hSame.closed.Load() || !drv.HandleForSession(parentMain.ID).closed.Load() {
		t.Fatalf("expected both same-worktree parent and ephemeral child handles closed")
	}
	var sameGot protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionGet, map[string]any{"session_id": sameChild.Session.ID}, &sameGot); err != nil {
		t.Fatalf("session.get sameChild: %v", err)
	}
	if sameGot.Status != protocol.SessionStopped {
		t.Fatalf("expected same-worktree ephemeral child SessionStopped via pre-eviction cascade, got %s", sameGot.Status)
	}
	if liveCnt := srv.Orchestrator().LiveSessionCountForTest(); liveCnt != 0 {
		t.Fatalf("expected 0 live sessions after closing both worktrees, got %d", liveCnt)
	}
}

// -----------------------------------------------------------------------------
// 12. H4 Regression: PushDispatcher Suppresses Ephemeral Noise, Preserves Approval Alerts
// -----------------------------------------------------------------------------

func TestPushDispatcherEphemeralSuppressionAndApprovalException(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	sender := newRecordingPushSender()
	srv, _ := startTestServer(t, daemon.Config{
		HostID:             "host-eph-push",
		HostName:           "workstation",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		PushSender:         sender,
	})
	cli := dialLocalTestRPC(t, ctx, srv, srv.LocalToken())
	proj, _, _ := seedPushProjectAndSessions(t, ctx, srv.Store())

	// Register iOS (alert + Live Activity) and Android (alert) devices.
	var iosRec, androidRec protocol.PushDeviceRecord
	if err := cli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID:          "dev-ios-eph",
		Platform:          protocol.PushPlatformAPNs,
		Token:             "apns-eph-alert-tok",
		LiveActivityToken: "apns-eph-la-tok",
		Environment:       protocol.PushEnvSandbox,
		Topic:             "dev.skein.mobile",
		Locale:            "en-US",
	}, &iosRec); err != nil {
		t.Fatalf("push.register ios: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID: "dev-android-eph",
		Platform: protocol.PushPlatformFCM,
		Token:    "fcm-eph-alert-tok",
		Locale:   "en-US",
	}, &androidRec); err != nil {
		t.Fatalf("push.register android: %v", err)
	}

	// Create an ephemeral subagent session.
	now := time.Now().UTC().Truncate(time.Millisecond)
	ephSess := protocol.Session{
		ID:         "sess_ephemeral_worker",
		ProjectID:  proj.ID,
		WorktreeID: "wt_main",
		HostID:     "host-eph-push",
		Role:       protocol.BuiltinRoleTask,
		Ephemeral:  true,
		Title:      "Fast Ephemeral Subagent",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := srv.Store().CreateSession(ctx, ephSess); err != nil {
		t.Fatalf("CreateSession ephemeral: %v", err)
	}

	// 1. TurnStarted, TurnCompleted, and fatal SessionError on an ephemeral subagent MUST produce
	//    ZERO alert pushes and ZERO Dynamic Island Live Activity updates!
	for _, ev := range []struct {
		typ     protocol.EventType
		payload any
	}{
		{protocol.EventTurnStarted, protocol.TurnStartedPayload{TurnID: "t1", Prompt: "run fast check", Harness: protocol.HarnessCodex}},
		{protocol.EventTurnCompleted, protocol.TurnCompletedPayload{TurnID: "t1", Harness: protocol.HarnessCodex, StopReason: "end_turn"}},
		{protocol.EventSessionError, protocol.SessionErrorPayload{Error: protocol.RPCError{Code: protocol.CodeInternalError, Message: "boom"}, Recoverable: false}},
	} {
		env, err := srv.Store().AppendEvent(ctx, ephSess.ID, "t1", ev.typ, ev.payload)
		if err != nil {
			t.Fatalf("AppendEvent %s: %v", ev.typ, err)
		}
		srv.EventHub().Publish(env)
	}
	time.Sleep(300 * time.Millisecond)
	if got := sender.count(); got != 0 {
		t.Fatalf("expected 0 push/LiveActivity notifications for ephemeral turn/complete/error, got %d: %+v", got, sender.snapshot())
	}

	// 2. ApprovalRequested on an ephemeral subagent MUST still notify alert devices & Live Activity
	//    so human approvals are never silently orphaned!
	aprEnv, err := srv.Store().AppendEvent(ctx, ephSess.ID, "t2", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "apr-eph-1",
		SessionID:  ephSess.ID,
		TurnID:     "t2",
		Kind:       protocol.ApprovalCommand,
		Boundary:   protocol.BoundaryCommand,
		Command:    "go test ./...",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
		CreatedAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("AppendEvent approval.requested: %v", err)
	}
	srv.EventHub().Publish(aprEnv)

	notifs := sender.waitForCount(t, 3, 4*time.Second) // iOS alert + Android alert + iOS Live Activity
	var sawAlert, sawLA bool
	for _, n := range notifs {
		if n.Token == "apns-eph-alert-tok" || n.Token == "fcm-eph-alert-tok" {
			sawAlert = true
		}
		if n.Token == "apns-eph-la-tok" {
			sawLA = true
		}
	}
	if !sawAlert || !sawLA {
		t.Fatalf("expected approval on ephemeral child to dispatch both alert and Live Activity, got %+v", notifs)
	}

	// 3. Resolving the approval clears the ephemeral child out of Live Activity state cleanly.
	resEnv, err := srv.Store().AppendEvent(ctx, ephSess.ID, "t2", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "apr-eph-1",
		SessionID:  ephSess.ID,
		Decision:   protocol.DecisionApproveOnce,
		ResolvedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("AppendEvent approval.resolved: %v", err)
	}
	srv.EventHub().Publish(resEnv)
	sender.waitForCount(t, 4, 4*time.Second) // Live Activity end/idle update
}

// -----------------------------------------------------------------------------
// 13. M2 Regression: Exact 6-Child Parallel Fan-out Never Double-Counts Slots
// -----------------------------------------------------------------------------

func TestPeerSpawnParallelFanoutSixChildrenZeroDoubleCount(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {Harness: protocol.HarnessCodex},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "m2-fanout6"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}
	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Fanout6Parent", Harness: protocol.HarnessCodex,
	}, &parent); err != nil {
		t.Fatalf("create parent: %v", err)
	}
	peerToken := drv.HandleForSession(parent.ID).extraEnv["SKEIN_PEER_TOKEN"]

	// Run 3 rounds of simultaneous 6-child fan-outs (the exact cap). Without early slot release
	// after StartPeerTurn, concurrent fan-out spuriously double-counts inFlight + activeSessions
	// and rejects 1+ of the 6 children with ERR_PEER_RATE_LIMITED!
	for round := 0; round < 3; round++ {
		drv.SetHoldNewTurns(true)
		const fanoutN = 6
		results := make([]protocol.PeerSpawnResult, fanoutN)
		errs := make([]error, fanoutN)
		var wg sync.WaitGroup
		gate := make(chan struct{})
		for i := 0; i < fanoutN; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				cli := dialLocalRPC(t, ctx, srv, peerToken)
				<-gate
				errs[idx] = cli.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
					Role:   protocol.BuiltinRoleTask,
					Title:  fmt.Sprintf("R%d-Worker-%d", round+1, idx+1),
					Prompt: fmt.Sprintf("parallel task r%d-%d", round+1, idx+1),
				}, &results[idx])
			}(i)
		}
		close(gate)
		wg.Wait()

		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d worker %d failed (possible slot double-counting): %v", round+1, i+1, err)
			}
		}

		drv.SetHoldNewTurns(false)
		for _, r := range results {
			if h := drv.HandleForSession(r.Session.ID); h != nil {
				h.ReleaseAllTurns()
			}
		}
		waitForCondition(t, 5*time.Second, fmt.Sprintf("round %d ephemeral children auto-sleep", round+1), func() bool {
			return srv.Orchestrator().LiveSessionCountForTest() == 1
		})
	}
}

// -----------------------------------------------------------------------------
// 14. M4 Regression: Handoff Subagent Dedup Falls Back to ChildSessionID
// -----------------------------------------------------------------------------

func TestHandoffSubagentDedupFallbackChildSessionID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "m4-handoff"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var sess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "HandoffDedup", Harness: protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	st := srv.Store()
	// Emit running + done subagent WorkLogEntries with empty EntryID but shared ChildSessionID.
	if _, err := st.AppendEvent(ctx, sess.ID, "turn_1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "",
		TurnID:  "turn_1",
		Kind:    "subagent",
		Title:   "Lint Check",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child_empty_entry_1",
			Role:           "task",
			Harness:        protocol.HarnessCodex,
			Model:          "gpt-5-mini",
			Ephemeral:      true,
		},
	}); err != nil {
		t.Fatalf("append running worklog: %v", err)
	}
	if _, err := st.AppendEvent(ctx, sess.ID, "turn_1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID:   "",
		TurnID:    "turn_1",
		Kind:      "subagent",
		Title:     "Lint Check",
		Status:    "done",
		FilePaths: []string{"internal/daemon/handoff.go"},
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child_empty_entry_1",
			Role:           "task",
			Harness:        protocol.HarnessCodex,
			Model:          "gpt-5-mini",
			Ephemeral:      true,
			FinalReply:     "All lint checks passed with 0 issues.",
		},
	}); err != nil {
		t.Fatalf("append done worklog: %v", err)
	}

	pkt, err := daemon.BuildContextHandoff(ctx, st, daemon.HandoffBuildOptions{
		SourceSessionID: sess.ID,
		SourceHarness:   protocol.HarnessCodex,
		TargetHarness:   protocol.HarnessOMP,
		Mode:            daemon.HandoffModeFull,
	})
	if err != nil {
		t.Fatalf("BuildContextHandoff: %v", err)
	}
	if count := strings.Count(pkt.PromptText, "[subagent]"); count != 1 {
		t.Fatalf("expected running+done subagent entries with empty EntryID to collapse into 1 line via ChildSessionID, got %d:\n%s", count, pkt.PromptText)
	}
	if !strings.Contains(pkt.PromptText, "All lint checks passed with 0 issues.") {
		t.Fatalf("expected collapsed subagent line to retain terminal reply, got:\n%s", pkt.PromptText)
	}
}

// -----------------------------------------------------------------------------
// 15. Regression: Ephemeral Role-Subagent File Rollup, Zero Parent-Child False
//     Overlap, Parent-Sibling Conflict Steering & WorkLogEntry(kind="subagent")
// -----------------------------------------------------------------------------

func TestEphemeralRoleSubagentFileRollupAndParentSiblingOverlap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	drv.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Default: true, Efforts: []string{"low", "medium", "high"}},
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Efforts: []string{"low", "medium"}},
	})

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "low",
				When:    "fast ephemeral helper",
			},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "eph-rollup"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID:       proj.ID,
		Policy:          ptrMode(protocol.PeerPolicyAutoCollaborate),
		SteerOnConflict: ptrBool(true),
		WakeCooldownSec: ptrInt(0),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy_set: %v", err)
	}

	var parentA, sibB protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Parent-A", Harness: protocol.HarnessCodex,
	}, &parentA); err != nil {
		t.Fatalf("create parentA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Sibling-B", Harness: protocol.HarnessCodex,
	}, &sibB); err != nil {
		t.Fatalf("create sibB: %v", err)
	}

	hParent := drv.HandleForSession(parentA.ID)
	hSib := drv.HandleForSession(sibB.ID)
	hParent.SetHoldTurns(true)
	hSib.SetHoldTurns(true)
	t.Cleanup(func() {
		drv.SetHoldNewTurns(false)
		hParent.SetHoldTurns(false)
		hSib.SetHoldTurns(false)
		hParent.ReleaseAllTurns()
		hSib.ReleaseAllTurns()
	})

	var tParent, tSib daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: parentA.ID, Prompt: "coordinate roles update"},
	}, &tParent); err != nil {
		t.Fatalf("turn.start parentA: %v", err)
	}
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{SessionID: sibB.ID, Prompt: "parallel roles work"},
	}, &tSib); err != nil {
		t.Fatalf("turn.start sibB: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	// Spawn ephemeral task child from working parentA with turn held open.
	peerParent := dialLocalRPC(t, ctx, srv, hParent.extraEnv["SKEIN_PEER_TOKEN"])
	drv.SetHoldNewTurns(true)
	var spawnRes protocol.PeerSpawnResult
	if err := peerParent.Call(ctx, protocol.MethodPeerSpawn, protocol.PeerSpawnParams{
		Role:   protocol.BuiltinRoleTask,
		Title:  "RoleHelper",
		Prompt: "update shared/roles.go",
	}, &spawnRes); err != nil {
		t.Fatalf("peer.spawn task: %v", err)
	}
	drv.SetHoldNewTurns(false)

	child := spawnRes.Session
	if !child.Ephemeral || child.ParentSessionID != parentA.ID {
		t.Fatalf("expected ephemeral child with parent %q, got %+v", parentA.ID, child)
	}
	hChild := drv.HandleForSession(child.ID)
	if hChild == nil {
		t.Fatal("expected live handle for spawned ephemeral child")
	}
	t.Cleanup(func() {
		hChild.SetHoldTurns(false)
		hChild.ReleaseAllTurns()
	})
	srv.PeerPresence().Sync(ctx)

	// 1. Ephemeral child edits shared/roles.go -> rolls up to parentA with ZERO parent-child false overlap.
	childReqs := hChild.TurnRequests()
	if len(childReqs) != 1 {
		t.Fatalf("expected 1 active turn request on ephemeral child, got %d", len(childReqs))
	}
	if err := hChild.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, childReqs[0].TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_child_edit",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
		Locations:  []protocol.FileLocation{{Path: "shared/roles.go"}},
	}); err != nil {
		t.Fatalf("emit child edit: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	presParent, ok := srv.PeerPresence().GetSessionPresence(parentA.ID)
	if !ok || !slices.Contains(presParent.TouchedFiles, "shared/roles.go") {
		t.Fatalf("expected shared/roles.go rolled up to parentA TouchedFiles, ok=%v files=%v", ok, presParent.TouchedFiles)
	}
	if ovs := srv.PeerPresence().OverlapsForProject(proj.ID); len(ovs) != 0 {
		t.Fatalf("parent and its own ephemeral child MUST NOT falsely overlap, got %+v", ovs)
	}
	if len(hParent.SteerRequests()) != 0 {
		t.Fatalf("expected 0 steers before sibling collision, got %+v", hParent.SteerRequests())
	}

	// 2. Working Sibling B edits shared/roles.go -> clean FileOverlap between parentA and sibB ONLY
	//    (never exposing ephemeral child ID) and conflict steers sent to parentA + sibB!
	if err := hSib.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tSib.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_sib_edit",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
		Locations:  []protocol.FileLocation{{Path: "shared/roles.go"}},
	}); err != nil {
		t.Fatalf("emit sibB edit: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	wantPair := []string{parentA.ID, sibB.ID}
	slices.Sort(wantPair)
	ovs := srv.PeerPresence().OverlapsForProject(proj.ID)
	if len(ovs) != 1 || ovs[0].FilePath != "shared/roles.go" || !slices.Equal(ovs[0].SessionIDs, wantPair) {
		t.Fatalf("expected 1 overlap on shared/roles.go between %v (excluding ephemeral %s), got %+v", wantPair, child.ID, ovs)
	}
	waitForCondition(t, 4*time.Second, "both parentA and sibB steered on rolled-up overlap", func() bool {
		return len(hParent.SteerRequests()) == 1 && len(hSib.SteerRequests()) == 1
	})
	if strings.Contains(hParent.SteerRequests()[0].Instruction, child.ID) || strings.Contains(hSib.SteerRequests()[0].Instruction, child.ID) {
		t.Fatalf("conflict steers must NOT expose hidden ephemeral child ID %q: parent=%q sib=%q",
			child.ID, hParent.SteerRequests()[0].Instruction, hSib.SteerRequests()[0].Instruction)
	}
	if !strings.Contains(hParent.SteerRequests()[0].Instruction, sibB.ID) || !strings.Contains(hSib.SteerRequests()[0].Instruction, parentA.ID) {
		t.Fatalf("expected steers to cite parentA <-> sibB: parent=%q sib=%q",
			hParent.SteerRequests()[0].Instruction, hSib.SteerRequests()[0].Instruction)
	}

	// 3. WorkLogEntry(Kind="subagent", FilePaths=...) on working parentA attributes to both TouchedFiles and active overlaps.
	if err := hParent.cfg.Sink.Emit(ctx, protocol.EventWorkLogEntry, tParent.TurnID, protocol.WorkLogPayload{
		EntryID:   "wl_subagent_direct",
		TurnID:    tParent.TurnID,
		Kind:      "subagent",
		Title:     "Task Worker",
		Status:    "done",
		FilePaths: []string{"pkg/worklog_subagent.go"},
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child_wl_1",
			Role:           protocol.BuiltinRoleTask,
			Harness:        protocol.HarnessCodex,
			Ephemeral:      true,
		},
	}); err != nil {
		t.Fatalf("emit parent subagent worklog: %v", err)
	}
	if err := hSib.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tSib.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_sib_wl",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
		Locations:  []protocol.FileLocation{{Path: "pkg/worklog_subagent.go"}},
	}); err != nil {
		t.Fatalf("emit sibB worklog collision: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	presParent, _ = srv.PeerPresence().GetSessionPresence(parentA.ID)
	if !slices.Contains(presParent.TouchedFiles, "pkg/worklog_subagent.go") {
		t.Fatalf("expected pkg/worklog_subagent.go in parentA TouchedFiles, got %v", presParent.TouchedFiles)
	}
	ovs = srv.PeerPresence().OverlapsForProject(proj.ID)
	foundWLOverlap := false
	for _, ov := range ovs {
		if ov.FilePath == "pkg/worklog_subagent.go" && slices.Equal(ov.SessionIDs, wantPair) {
			foundWLOverlap = true
		}
	}
	if !foundWLOverlap {
		t.Fatalf("expected overlap on pkg/worklog_subagent.go between %v, got %+v", wantPair, ovs)
	}

	// 4. Finish child and parentA -> idle parentA receiving late WorkLogEntry(kind="subagent") records
	//    historical TouchedFiles WITHOUT polluting activeTurnFiles or triggering false overlaps!
	hChild.SetHoldTurns(false)
	hChild.ReleaseAllTurns()
	hParent.SetHoldTurns(false)
	hParent.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, parentA.ID, tParent.TurnID)
	srv.PeerPresence().Sync(ctx)

	if err := hParent.cfg.Sink.Emit(ctx, protocol.EventWorkLogEntry, "", protocol.WorkLogPayload{
		EntryID:   "wl_subagent_late",
		Kind:      "subagent",
		Title:     "Late Worker",
		Status:    "done",
		FilePaths: []string{"pkg/late_after_idle.go"},
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "child_wl_late",
			Role:           protocol.BuiltinRoleTask,
			Harness:        protocol.HarnessCodex,
			Ephemeral:      true,
		},
	}); err != nil {
		t.Fatalf("emit late subagent worklog on idle parent: %v", err)
	}
	if err := hSib.cfg.Sink.Emit(ctx, protocol.EventToolCallStarted, tSib.TurnID, protocol.ToolCallPayload{
		ToolCallID: "tc_sib_late",
		Name:       "edit_file",
		Kind:       "edit",
		Status:     "running",
		Locations:  []protocol.FileLocation{{Path: "pkg/late_after_idle.go"}},
	}); err != nil {
		t.Fatalf("emit sibB late file edit: %v", err)
	}
	srv.PeerPresence().Sync(ctx)

	presParent, _ = srv.PeerPresence().GetSessionPresence(parentA.ID)
	if !slices.Contains(presParent.TouchedFiles, "pkg/late_after_idle.go") {
		t.Fatalf("expected idle parentA to keep historical TouchedFiles pkg/late_after_idle.go, got %v", presParent.TouchedFiles)
	}
	if ovs := srv.PeerPresence().OverlapsForProject(proj.ID); len(ovs) != 0 {
		t.Fatalf("idle parentA MUST NOT produce overlaps after late subagent worklog, got %+v", ovs)
	}
	// Ambient preamble prepared right before parentA starts its next turn MUST NOT see stale activeTurnFiles.
	preXML := srv.PeerPresence().BuildAmbientPreamble(ctx, parentA.ID, proj.ID, protocol.PeerDefaultTokenCap)
	if strings.Contains(preXML, "<overlaps") {
		t.Fatalf("expected no stale <overlaps> in idle parentA's next-turn preamble, got:\n%s", preXML)
	}
}

// -----------------------------------------------------------------------------
// 16. Track A: Explicit `@role` Direct Role Dispatch (Zero Flagship Invocation,
//     Native Subagent Card Ordering, Context Flow-Back & Parent Context Handoff)
// -----------------------------------------------------------------------------

func TestDirectRoleDispatchTrackAFullFlowAndContextFlowBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drvParent := newPeerTestDriver(protocol.HarnessOMP, true)
	drvParent.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6", Default: true, Efforts: []string{"medium", "high"}},
	})
	drvWorker := newRoleRichDriver(protocol.HarnessCodex)
	drvWorker.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Default: true, Efforts: []string{"low", "medium"}},
	})
	drvWorker.finalReply = "Added unit tests for internal/foo.go; all checks green."
	drvWorker.touchedFile = "internal/foo.go"
	drvWorker.additions = 24
	drvWorker.deletions = 2
	drvWorker.usage = &protocol.TokenUsage{
		InputTokens:  900,
		OutputTokens: 280,
	}

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvParent, drvWorker},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleDefault: {
				Harness: protocol.HarnessOMP,
				Model:   "claude-sonnet-4-6",
			},
			protocol.BuiltinRoleTask: {
				Harness:    protocol.HarnessCodex,
				Model:      "gpt-5-mini",
				Effort:     "low",
				AccessMode: protocol.AccessAutoEdit,
				When:       "Fast focused implementation worker",
			},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "direct-role-a"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	// Explicitly keep ask_on_wake policy to verify human `@task` direct dispatch bypasses approval popup!
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAskOnWake),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}

	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Flagship-Lead", Harness: protocol.HarnessOMP, Model: "claude-sonnet-4-6",
	}, &parent); err != nil {
		t.Fatalf("session.create parent: %v", err)
	}
	hParent := drvParent.HandleForSession(parent.ID)

	// 1. Direct `@task` dispatch on Turn 1 with a forwarded `@file` attachment.
	var turn1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "@task 帮我给 foo.go 补单测",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "codex/gpt-5-mini · low"},
				{Kind: "file", Path: "internal/foo.go"},
			},
		},
	}, &turn1); err != nil {
		t.Fatalf("turn.start direct @task: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, turn1.TurnID)

	// Flagship parent harness MUST NOT have been invoked at all!
	if got := len(hParent.TurnRequests()); got != 0 {
		t.Fatalf("expected ZERO flagship parent TurnRequests on direct @task dispatch, got %d: %+v", got, hParent.TurnRequests())
	}

	// Verify child worker spawned on exact role Harness/Model/Effort/AccessMode and received clean task + file attachment.
	drvWorker.mu.Lock()
	if len(drvWorker.handles) != 1 {
		drvWorker.mu.Unlock()
		t.Fatalf("expected 1 worker handle spawned, got %d", len(drvWorker.handles))
	}
	hChild1 := drvWorker.handles[0]
	drvWorker.mu.Unlock()

	if hChild1.cfg.Model != "gpt-5-mini" || hChild1.cfg.ReasoningEffort != "low" || hChild1.cfg.AccessMode != protocol.AccessAutoEdit {
		t.Fatalf("unexpected child role config: model=%q effort=%q mode=%q", hChild1.cfg.Model, hChild1.cfg.ReasoningEffort, hChild1.cfg.AccessMode)
	}
	hChild1.mu.Lock()
	childReqs1 := slices.Clone(hChild1.turnReqs)
	hChild1.mu.Unlock()
	if len(childReqs1) != 1 {
		t.Fatalf("expected 1 child turn request, got %d", len(childReqs1))
	}
	if childReqs1[0].Prompt != "帮我给 foo.go 补单测" {
		t.Fatalf("expected clean first-turn child prompt without parent_session_context prefix, got %q", childReqs1[0].Prompt)
	}
	if strings.Contains(childReqs1[0].Prompt, "<parent_session_context>") {
		t.Fatalf("Turn-1 parent must not inject <parent_session_context>, got %q", childReqs1[0].Prompt)
	}
	hasFileAtt := false
	for _, att := range childReqs1[0].Attachments {
		if att.Kind == protocol.ContextAttachmentRole {
			t.Fatalf("role attachment must not be forwarded to child session: %+v", att)
		}
		if att.Kind == "file" && att.Path == "internal/foo.go" {
			hasFileAtt = true
		}
	}
	if !hasFileAtt {
		t.Fatalf("expected non-role file attachment forwarded to child, got %+v", childReqs1[0].Attachments)
	}

	// Verify exact parent timeline sequence for turn1:
	// EventTurnStarted -> WorkLog(running) -> WorkLog(done) -> EventMessageCompleted -> EventTurnCompleted
	var rep protocol.ReplayEventsResult
	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: parent.ID,
		Limit:     200,
	}, &rep); err != nil {
		t.Fatalf("events.replay parent: %v", err)
	}
	var (
		seqTurnStart, seqWLRunning, seqWLDone, seqMsgDone, seqTurnDone uint64
		startedPayload                                                 protocol.TurnStartedPayload
		doneWL                                                         protocol.WorkLogPayload
		msgPayload                                                     protocol.MessageCompletedPayload
		compPayload                                                    protocol.TurnCompletedPayload
	)
	for _, env := range rep.Events {
		if env.TurnID != turn1.TurnID {
			continue
		}
		switch env.Type {
		case protocol.EventTurnStarted:
			seqTurnStart = env.Seq
			_ = json.Unmarshal(env.Payload, &startedPayload)
		case protocol.EventWorkLogEntry:
			var wl protocol.WorkLogPayload
			if json.Unmarshal(env.Payload, &wl) == nil && wl.Kind == "subagent" {
				if wl.Status == "running" {
					seqWLRunning = env.Seq
				} else if wl.Status == "done" {
					seqWLDone = env.Seq
					doneWL = wl
				}
			}
		case protocol.EventMessageCompleted:
			seqMsgDone = env.Seq
			_ = json.Unmarshal(env.Payload, &msgPayload)
		case protocol.EventTurnCompleted:
			seqTurnDone = env.Seq
			_ = json.Unmarshal(env.Payload, &compPayload)
		}
	}
	if seqTurnStart == 0 || seqWLRunning == 0 || seqWLDone == 0 || seqMsgDone == 0 || seqTurnDone == 0 {
		t.Fatalf("missing expected direct-role timeline events: start=%d run=%d done=%d msg=%d complete=%d",
			seqTurnStart, seqWLRunning, seqWLDone, seqMsgDone, seqTurnDone)
	}
	if !(seqTurnStart < seqWLRunning && seqWLRunning < seqWLDone && seqWLDone < seqMsgDone && seqMsgDone < seqTurnDone) {
		t.Fatalf("timeline event ordering violated: start=%d run=%d done=%d msg=%d complete=%d",
			seqTurnStart, seqWLRunning, seqWLDone, seqMsgDone, seqTurnDone)
	}
	if startedPayload.Prompt != "@task 帮我给 foo.go 补单测" {
		t.Fatalf("unexpected TurnStarted prompt: %q", startedPayload.Prompt)
	}
	foundCleanRoleAtt := false
	for _, att := range startedPayload.Attachments {
		if att.Kind == protocol.ContextAttachmentRole && att.Path == "task" && att.Content == "codex/gpt-5-mini · low" {
			foundCleanRoleAtt = true
		}
	}
	if !foundCleanRoleAtt {
		t.Fatalf("expected clean role chip in persisted EventTurnStarted, got %+v", startedPayload.Attachments)
	}
	if doneWL.Subagent == nil || doneWL.Subagent.Role != "task" || doneWL.Subagent.Harness != protocol.HarnessCodex || doneWL.Subagent.Model != "gpt-5-mini" {
		t.Fatalf("unexpected settled subagent worklog: %+v", doneWL)
	}
	if msgPayload.Role != protocol.RoleAssistant || msgPayload.Content != drvWorker.finalReply {
		t.Fatalf("unexpected parent assistant MessageCompleted: %+v", msgPayload)
	}
	if compPayload.StopReason != "end_turn" {
		t.Fatalf("unexpected TurnCompleted StopReason: %+v", compPayload)
	}

	// Verify usage was recorded ONCE (child only, no double-count on parent).
	var usageSum protocol.UsageSummaryResult
	if err := adminCli.Call(ctx, protocol.MethodUsageSummary, protocol.UsageSummaryParams{
		ProjectID: proj.ID,
		Range:     protocol.UsageRangeAll,
	}, &usageSum); err != nil {
		t.Fatalf("usage.summary: %v", err)
	}
	if usageSum.Totals.Turns != 1 {
		t.Fatalf("expected exactly 1 recorded usage turn (no parent double-count), got %+v", usageSum.Totals)
	}

	// 2. Context flow-back: Next normal flagship turn receives <skein_direct_role_result>
	//    while persisted Turn 2 EventTurnStarted stays clean.
	var turn2 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "总结一下刚才做的改动",
		},
	}, &turn2); err != nil {
		t.Fatalf("turn.start flagship #2: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, turn2.TurnID)

	parentReqs := hParent.TurnRequests()
	if len(parentReqs) != 1 {
		t.Fatalf("expected 1 flagship parent TurnRequest after Turn 2, got %d", len(parentReqs))
	}
	if !strings.Contains(parentReqs[0].Prompt, "<skein_direct_role_result") ||
		!strings.Contains(parentReqs[0].Prompt, `role="task"`) ||
		!strings.Contains(parentReqs[0].Prompt, "Added unit tests for internal/foo.go") ||
		!strings.Contains(parentReqs[0].Prompt, "internal/foo.go") ||
		!strings.Contains(parentReqs[0].Prompt, "总结一下刚才做的改动") {
		t.Fatalf("expected flagship Turn 2 prompt to include compact direct-role flow-back context, got:\n%s", parentReqs[0].Prompt)
	}
	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: parent.ID, Limit: 200,
	}, &rep); err != nil {
		t.Fatalf("events.replay turn2: %v", err)
	}
	for _, env := range rep.Events {
		if env.TurnID == turn2.TurnID && env.Type == protocol.EventTurnStarted {
			var p protocol.TurnStartedPayload
			_ = json.Unmarshal(env.Payload, &p)
			if p.Prompt != "总结一下刚才做的改动" || strings.Contains(p.Prompt, "<skein_direct_role_result") {
				t.Fatalf("persisted Turn 2 EventTurnStarted must stay clean, got %q", p.Prompt)
			}
		}
	}

	// 3. Prior parent conversation handoff: Turn 3 direct `@task` prepends <parent_session_context>
	//    to child prompt while keeping SubagentRunMeta.Prompt clean!
	var turn3 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "@task 继续重构一下",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "codex/gpt-5-mini · low"},
			},
		},
	}, &turn3); err != nil {
		t.Fatalf("turn.start direct @task #3: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, turn3.TurnID)

	if len(hParent.TurnRequests()) != 1 {
		t.Fatalf("direct @task #3 must not invoke parent flagship harness, got %d requests", len(hParent.TurnRequests()))
	}
	drvWorker.mu.Lock()
	hChild2 := drvWorker.handles[len(drvWorker.handles)-1]
	drvWorker.mu.Unlock()
	hChild2.mu.Lock()
	childReqs2 := slices.Clone(hChild2.turnReqs)
	hChild2.mu.Unlock()
	if len(childReqs2) != 1 || !strings.Contains(childReqs2[0].Prompt, "<parent_session_context>") || !strings.Contains(childReqs2[0].Prompt, "继续重构一下") {
		t.Fatalf("expected Turn 3 child prompt to include <parent_session_context> + task, got %+v", childReqs2)
	}
	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: parent.ID, Limit: 200,
	}, &rep); err != nil {
		t.Fatalf("events.replay turn3: %v", err)
	}
	foundCleanCardPrompt := false
	for _, env := range rep.Events {
		if env.TurnID == turn3.TurnID && env.Type == protocol.EventWorkLogEntry {
			var wl protocol.WorkLogPayload
			if json.Unmarshal(env.Payload, &wl) == nil && wl.Subagent != nil && wl.Status == "done" {
				if wl.Subagent.Prompt != "继续重构一下" {
					t.Fatalf("expected clean SubagentRunMeta.Prompt on card, got %q", wl.Subagent.Prompt)
				}
				foundCleanCardPrompt = true
			}
		}
	}
	if !foundCleanCardPrompt {
		t.Fatal("expected settled subagent worklog card for Turn 3")
	}
}

// -----------------------------------------------------------------------------
// 17. Track A Edge Cases: Sleeping Parent Zero Cold-Start, Mid-Flight CancelTurn,
//     and Unavailable Role Graceful Error Recovery
// -----------------------------------------------------------------------------

func TestDirectRoleDispatchSleepingParentNoColdStartAndCancelAndError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	drvParent := newPeerTestDriver(protocol.HarnessOMP, true)
	drvParent.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6", Default: true},
	})
	drvWorker := newPeerTestDriver(protocol.HarnessCodex, true)
	drvWorker.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Default: true, Efforts: []string{"low"}},
	})

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvParent, drvWorker},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleDefault: {Harness: protocol.HarnessOMP, Model: "claude-sonnet-4-6"},
			protocol.BuiltinRoleTask:    {Harness: protocol.HarnessCodex, Model: "gpt-5-mini", Effort: "low"},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "direct-edge"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Sleeping-Parent", Harness: protocol.HarnessOMP,
	}, &parent); err != nil {
		t.Fatalf("session.create parent: %v", err)
	}
	// Put parent to sleep so it has zero live harness subprocess.
	if err := adminCli.Call(ctx, protocol.MethodSessionSleep, map[string]any{"session_id": parent.ID}, nil); err != nil {
		t.Fatalf("session.sleep parent: %v", err)
	}
	drvParent.mu.Lock()
	parentStartCountBefore := len(drvParent.handles)
	drvParent.mu.Unlock()

	// 1. Direct `@task` on sleeping parent MUST NOT cold-start parent driver!
	var sendRes protocol.SendTurnResult
	if err := adminCli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: parent.ID,
		Prompt:    "@task quick lint check",
		Attachments: []protocol.ContextAttachment{
			{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "codex/gpt-5-mini · low"},
		},
	}, &sendRes); err != nil {
		t.Fatalf("turn.send direct @task on sleeping parent: %v", err)
	}
	if sendRes.Action != "started" || sendRes.TurnID == "" {
		t.Fatalf("expected started direct turn, got %+v", sendRes)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, sendRes.TurnID)

	drvParent.mu.Lock()
	parentStartCountAfter := len(drvParent.handles)
	drvParent.mu.Unlock()
	if parentStartCountAfter != parentStartCountBefore {
		t.Fatalf("sleeping parent MUST NOT cold-start on direct @task dispatch: before=%d after=%d", parentStartCountBefore, parentStartCountAfter)
	}
	// Wait for ephemeral child to auto-sleep and verify zero lingering live handles (lightweight parent evicted too!).
	waitForCondition(t, 5*time.Second, "all live handles evicted after sleeping-parent direct role turn", func() bool {
		return srv.Orchestrator().LiveSessionCountForTest() == 0
	})

	// 2. CancelTurn mid-flight during direct `@task` cancels child and settles parent turn as cancelled.
	drvWorker.SetHoldNewTurns(true)
	var cancelTurnRes daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "@task long running migration",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "codex/gpt-5-mini · low"},
			},
		},
	}, &cancelTurnRes); err != nil {
		drvWorker.SetHoldNewTurns(false)
		t.Fatalf("turn.start held direct @task: %v", err)
	}
	drvWorker.SetHoldNewTurns(false)

	var runningChildHandle *peerTestHandle
	waitForCondition(t, 4*time.Second, "direct role child handle active", func() bool {
		drvWorker.mu.Lock()
		defer drvWorker.mu.Unlock()
		if len(drvWorker.handles) < 2 {
			return false
		}
		runningChildHandle = drvWorker.handles[len(drvWorker.handles)-1]
		return len(runningChildHandle.TurnRequests()) >= 1
	})

	if err := adminCli.Call(ctx, protocol.MethodTurnCancel, map[string]any{
		"session_id": parent.ID,
		"turn_id":    cancelTurnRes.TurnID,
	}, nil); err != nil {
		t.Fatalf("turn.cancel parent direct role: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, cancelTurnRes.TurnID)

	if !runningChildHandle.closed.Load() {
		t.Fatal("expected ephemeral direct-role child handle to be closed on parent CancelTurn")
	}
	var rep protocol.ReplayEventsResult
	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: parent.ID, Limit: 200,
	}, &rep); err != nil {
		t.Fatalf("events.replay cancel: %v", err)
	}
	var sawCancelComplete, sawFailedWL bool
	for _, env := range rep.Events {
		if env.TurnID != cancelTurnRes.TurnID {
			continue
		}
		if env.Type == protocol.EventTurnCompleted {
			var tc protocol.TurnCompletedPayload
			if json.Unmarshal(env.Payload, &tc) == nil && tc.StopReason == "cancelled" {
				sawCancelComplete = true
			}
		}
		if env.Type == protocol.EventWorkLogEntry {
			var wl protocol.WorkLogPayload
			if json.Unmarshal(env.Payload, &wl) == nil && wl.Kind == "subagent" && wl.Status == "failed" {
				sawFailedWL = true
			}
		}
	}
	if !sawCancelComplete || !sawFailedWL {
		t.Fatalf("expected cancelled TurnCompleted and failed subagent WorkLogEntry, got cancel=%v failedWL=%v", sawCancelComplete, sawFailedWL)
	}
	if srv.Orchestrator().IsSessionRunning(parent.ID) {
		t.Fatal("parent must not remain running after cancelling direct-role turn")
	}

	// 3. Unconfigured/unavailable target role (`@review`) emits EventSessionError + EventTurnCompleted(error),
	//    releases activeTurn cleanly, and does NOT wedge the parent session!
	var errTurn daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "@review audit the diff",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentRole, Path: "review"},
			},
		},
	}, &errTurn); err != nil {
		t.Fatalf("turn.start unavailable @review: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, errTurn.TurnID)

	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: parent.ID, Limit: 200,
	}, &rep); err != nil {
		t.Fatalf("events.replay errTurn: %v", err)
	}
	var sawErrEvent, sawErrComplete bool
	for _, env := range rep.Events {
		if env.TurnID != errTurn.TurnID {
			continue
		}
		if env.Type == protocol.EventSessionError {
			sawErrEvent = true
		}
		if env.Type == protocol.EventTurnCompleted {
			var tc protocol.TurnCompletedPayload
			if json.Unmarshal(env.Payload, &tc) == nil && tc.StopReason == "error" {
				sawErrComplete = true
			}
		}
	}
	if !sawErrEvent || !sawErrComplete {
		t.Fatalf("expected EventSessionError + EventTurnCompleted(error) for unavailable @review, got errEv=%v errComp=%v", sawErrEvent, sawErrComplete)
	}
	if srv.Orchestrator().IsSessionRunning(parent.ID) {
		t.Fatal("parent session must not remain wedged running after failed direct-role dispatch")
	}

	// Verify subsequent normal turn on parent works smoothly (lazily wakes parent harness).
	var followUp daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "Normal flagship follow-up",
		},
	}, &followUp); err != nil {
		t.Fatalf("turn.start follow-up after error: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, followUp.TurnID)
}

// -----------------------------------------------------------------------------
// 18. Track B: Compound `@role` Orchestration Hydration (Turn, Steer, Policy & Ephemeral Guard)
// -----------------------------------------------------------------------------

func TestCompoundRoleMentionHydrationTrackBAndSteerAndEphemeralGuard(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvParent := newPeerTestDriver(protocol.HarnessOMP, true)
	drvParent.SetModels([]protocol.ModelInfo{
		{ID: "claude-sonnet-4-6", DisplayName: "Claude Sonnet 4.6", Default: true, Efforts: []string{"medium", "high"}},
	})
	drvWorker := newPeerTestDriver(protocol.HarnessCodex, true)
	drvWorker.SetModels([]protocol.ModelInfo{
		{ID: "gpt-5-mini", DisplayName: "GPT-5 Mini", Default: true, Efforts: []string{"low", "medium"}},
		{ID: "gpt-5-codex", DisplayName: "GPT-5 Codex", Efforts: []string{"high"}},
	})

	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drvParent, drvWorker},
		SkipCatalogPrewarm: true,
		ModelRoles: map[string]protocol.ModelRoleConfig{
			protocol.BuiltinRoleDefault: {Harness: protocol.HarnessOMP, Model: "claude-sonnet-4-6"},
			protocol.BuiltinRoleTask: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-mini",
				Effort:  "low",
				When:    "Implement focused code changes",
			},
			protocol.BuiltinRoleReview: {
				Harness: protocol.HarnessCodex,
				Model:   "gpt-5-codex",
				Effort:  "high",
				When:    "Read-only security and bug review",
			},
		},
	})
	adminCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var proj daemon.ProjectOpenResult
	if err := adminCli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo, Name: "compound-role"}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var polRes protocol.PeerPolicySetResult
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAutoCollaborate),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set: %v", err)
	}

	var parent protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID, Title: "Orchestrator-Parent", Harness: protocol.HarnessOMP,
	}, &parent); err != nil {
		t.Fatalf("session.create parent: %v", err)
	}
	hParent := drvParent.HandleForSession(parent.ID)
	hParent.SetHoldTurns(true)
	t.Cleanup(func() {
		hParent.SetHoldTurns(false)
		hParent.ReleaseAllTurns()
	})

	// 1. Compound multi-role prompt runs on parent flagship harness and hydrates BOTH <skein_mentioned_role> XML blocks.
	var turn1 daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "先分析再让 @task 写单测并让 @review 审一下",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "codex/gpt-5-mini · low"},
				{Kind: protocol.ContextAttachmentRole, Path: "review", Content: "codex/gpt-5-codex · high"},
				{Kind: protocol.ContextAttachmentRole, Path: "research", Content: "unconfigured"},
			},
		},
	}, &turn1); err != nil {
		t.Fatalf("turn.start compound: %v", err)
	}
	waitForCondition(t, 4*time.Second, "compound turn reached parent harness", func() bool {
		return len(hParent.TurnRequests()) >= 1
	})

	// Must NOT have spawned any worker automatically via Track A.
	drvWorker.mu.Lock()
	workerCount := len(drvWorker.handles)
	drvWorker.mu.Unlock()
	if workerCount != 0 {
		t.Fatalf("compound multi-role turn must run on parent harness, not Track A auto-spawn; workerCount=%d", workerCount)
	}

	req1 := hParent.TurnRequests()[0]
	roleContent := map[string]string{}
	for _, att := range req1.Attachments {
		if att.Kind == protocol.ContextAttachmentRole {
			roleContent[att.Path] = att.Content
		}
	}
	taskXML := roleContent["task"]
	if !strings.Contains(taskXML, `<skein_mentioned_role name="task"`) ||
		!strings.Contains(taskXML, `harness="codex"`) ||
		!strings.Contains(taskXML, `model="gpt-5-mini"`) ||
		!strings.Contains(taskXML, `<when>Implement focused code changes</when>`) ||
		!strings.Contains(taskXML, `skeind peer spawn --role task`) {
		t.Fatalf("unexpected hydrated @task XML:\n%s", taskXML)
	}
	reviewXML := roleContent["review"]
	if !strings.Contains(reviewXML, `<skein_mentioned_role name="review"`) ||
		!strings.Contains(reviewXML, `access_mode="plan"`) ||
		!strings.Contains(reviewXML, `skeind peer spawn --role review`) {
		t.Fatalf("unexpected hydrated @review XML:\n%s", reviewXML)
	}
	researchXML := roleContent["research"]
	if !strings.Contains(researchXML, `<skein_mentioned_role name="research"`) ||
		!strings.Contains(researchXML, `available="false"`) {
		t.Fatalf("expected unavailable XML for unconfigured @research, got:\n%s", researchXML)
	}

	// Persisted EventTurnStarted MUST stay clean (zero <skein_mentioned_role> XML).
	var rep protocol.ReplayEventsResult
	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: parent.ID, Limit: 200,
	}, &rep); err != nil {
		t.Fatalf("events.replay compound: %v", err)
	}
	for _, env := range rep.Events {
		if env.TurnID == turn1.TurnID && env.Type == protocol.EventTurnStarted {
			var p protocol.TurnStartedPayload
			_ = json.Unmarshal(env.Payload, &p)
			for _, att := range p.Attachments {
				if strings.Contains(att.Content, "<skein_mentioned_role") {
					t.Fatalf("persisted EventTurnStarted leaked hydrated XML: %+v", att)
				}
			}
		}
	}

	// 2. Mid-turn SteerTurn also hydrates `@role` on harness steer copy while keeping EventTurnSteered clean.
	if err := adminCli.Call(ctx, protocol.MethodTurnSteer, protocol.SteerTurnParams{
		SessionID:   parent.ID,
		TurnID:      turn1.TurnID,
		Instruction: "顺便让 @task 补一个边界用例",
		Attachments: []protocol.ContextAttachment{
			{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "codex/gpt-5-mini · low"},
		},
	}, nil); err != nil {
		t.Fatalf("turn.steer with @task: %v", err)
	}
	waitForCondition(t, 4*time.Second, "steer received by parent handle", func() bool {
		return len(hParent.SteerRequests()) >= 1
	})
	steerReqs := hParent.SteerRequests()
	if len(steerReqs[0].Attachments) != 1 || !strings.Contains(steerReqs[0].Attachments[0].Content, `<skein_mentioned_role name="task"`) {
		t.Fatalf("expected hydrated @task XML on steer request, got %+v", steerReqs[0].Attachments)
	}
	if err := adminCli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: parent.ID, Limit: 200,
	}, &rep); err != nil {
		t.Fatalf("events.replay steer: %v", err)
	}
	for _, env := range rep.Events {
		if env.Type == protocol.EventTurnSteered {
			var p protocol.TurnSteeredPayload
			_ = json.Unmarshal(env.Payload, &p)
			for _, att := range p.Attachments {
				if strings.Contains(att.Content, "<skein_mentioned_role") {
					t.Fatalf("persisted EventTurnSteered leaked hydrated XML: %+v", att)
				}
			}
		}
	}

	hParent.SetHoldTurns(false)
	hParent.ReleaseAllTurns()
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, turn1.TurnID)

	// 3. Under ambient_read policy, compound `@role` hydrates delegatable="false".
	if err := adminCli.Call(ctx, protocol.MethodPeerPolicySet, protocol.PeerPolicySetParams{
		ProjectID: proj.ID,
		Policy:    ptrMode(protocol.PeerPolicyAmbientRead),
	}, &polRes); err != nil {
		t.Fatalf("peer.policy.set ambient_read: %v", err)
	}
	var turnRO daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: parent.ID,
			Prompt:    "帮我看看然后 @task 改一下",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "codex/gpt-5-mini · low"},
			},
		},
	}, &turnRO); err != nil {
		t.Fatalf("turn.start ambient_read compound: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, parent.ID, turnRO.TurnID)
	reqRO := hParent.TurnRequests()[len(hParent.TurnRequests())-1]
	foundDelegatableFalse := false
	for _, att := range reqRO.Attachments {
		if att.Kind == protocol.ContextAttachmentRole && strings.Contains(att.Content, `delegatable="false"`) {
			foundDelegatableFalse = true
		}
	}
	if !foundDelegatableFalse {
		t.Fatalf("expected delegatable=\"false\" under ambient_read policy, got %+v", reqRO.Attachments)
	}

	// 4. Ephemeral child session MUST NOT hydrate `@role` attachments (nor trigger Track A).
	var ephSess protocol.Session
	if err := adminCli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Ephemeral-Worker",
		Harness:   protocol.HarnessOMP,
		Ephemeral: true,
	}, &ephSess); err != nil {
		t.Fatalf("session.create ephemeral: %v", err)
	}
	hEph := drvParent.HandleForSession(ephSess.ID)
	var ephTurn daemon.StartTurnRPCResult
	if err := adminCli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: ephSess.ID,
			Prompt:    "@task try delegating recursively",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentRole, Path: "task", Content: "codex/gpt-5-mini · low"},
			},
		},
	}, &ephTurn); err != nil {
		t.Fatalf("turn.start ephemeral: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, ephSess.ID, ephTurn.TurnID)
	ephReqs := hEph.TurnRequests()
	if len(ephReqs) != 1 {
		t.Fatalf("expected ephemeral session to run on its own handle (no Track A dispatch), got %d", len(ephReqs))
	}
	for _, att := range ephReqs[0].Attachments {
		if strings.Contains(att.Content, "<skein_mentioned_role") {
			t.Fatalf("ephemeral session MUST NOT hydrate @role attachments, got %+v", att)
		}
	}
}
