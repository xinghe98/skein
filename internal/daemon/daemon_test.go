package daemon_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/relay"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/pkg/protocol"
	_ "modernc.org/sqlite"
)

// -----------------------------------------------------------------------------
// Mock Harness Driver & SessionHandle for Orchestration / Approval Tests
// -----------------------------------------------------------------------------

type mockDriver struct {
	kind           protocol.HarnessKind
	requireApprove bool

	mu      sync.Mutex
	handles []*mockSessionHandle
}

func newMockDriver(kind protocol.HarnessKind, requireApprove bool) *mockDriver {
	return &mockDriver{
		kind:           kind,
		requireApprove: requireApprove,
	}
}

func (d *mockDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *mockDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "Mock " + string(d.kind),
		Available:   true,
		Version:     "mock-1.0.0",
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanFork:             true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

var (
	_ adapter.Driver             = (*mockDriver)(nil)
	_ adapter.SessionForkStarter = (*mockDriver)(nil)
)

func (d *mockDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateTokens(); err != nil {
		return nil, err
	}
	sessCtx, cancel := context.WithCancel(context.Background())
	h := &mockSessionHandle{
		kind:           d.kind,
		cfg:            cfg,
		requireApprove: d.requireApprove,
		resumeToken:    "rtok_" + cfg.SessionID,
		model:          cfg.Model,
		effort:         cfg.ReasoningEffort,
		accessMode:     cfg.AccessMode,
		sessCtx:        sessCtx,
		cancel:         cancel,
	}
	d.mu.Lock()
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *mockDriver) StartForkedSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateForkConfig(); err != nil {
		return nil, err
	}
	sessCtx, cancel := context.WithCancel(context.Background())
	h := &mockSessionHandle{
		kind:           d.kind,
		cfg:            cfg,
		requireApprove: d.requireApprove,
		resumeToken:    "rtok_fork_" + cfg.SessionID + "_from_" + strings.TrimSpace(cfg.ForkSourceToken),
		model:          cfg.Model,
		accessMode:     cfg.AccessMode,
		sessCtx:        sessCtx,
		cancel:         cancel,
	}
	d.mu.Lock()
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *mockDriver) Handles() []*mockSessionHandle {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.handles)
}

type mockSessionHandle struct {
	kind           protocol.HarnessKind
	cfg            adapter.SessionConfig
	requireApprove bool
	resumeToken    string

	mu         sync.Mutex
	model      string
	effort     string
	accessMode protocol.AccessMode

	sessCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	closed  atomic.Bool
}

var (
	_ adapter.SessionHandle         = (*mockSessionHandle)(nil)
	_ adapter.ResumeTokenProvider   = (*mockSessionHandle)(nil)
	_ adapter.ReasoningEffortSetter = (*mockSessionHandle)(nil)
)

func (h *mockSessionHandle) Kind() protocol.HarnessKind { return h.kind }

func (h *mockSessionHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            true,
		CanFork:             true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func (h *mockSessionHandle) ResumeToken() string { return h.resumeToken }

func (h *mockSessionHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()

		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageDelta, req.TurnID, protocol.MessageDeltaPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Delta:     "Preparing action...",
		})

		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventToolCallStarted, req.TurnID, protocol.ToolCallPayload{
			ToolCallID: "tc_" + req.TurnID,
			Name:       "shell",
			Kind:       "execute",
			Status:     "running",
		})

		stopReason := "end_turn"
		content := "done: " + req.Prompt

		if h.requireApprove && h.cfg.Approvals != nil {
			res, err := h.cfg.Approvals.RequestApproval(h.sessCtx, protocol.ApprovalRequest{
				ApprovalID: "apr_" + req.TurnID,
				SessionID:  h.cfg.SessionID,
				TurnID:     req.TurnID,
				ToolCallID: "tc_" + req.TurnID,
				Kind:       protocol.ApprovalCommand,
				Command:    "echo verify",
				Cwd:        h.cfg.WorktreePath,
			})
			if err != nil {
				stopReason = "cancelled"
				content = "cancelled"
			} else {
				content = "approved(" + string(res.Decision) + "): " + req.Prompt
			}
		}

		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventToolCallUpdated, req.TurnID, protocol.ToolCallUpdatePayload{
			ToolCallID: "tc_" + req.TurnID,
			Status:     "done",
		})

		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   content,
		})

		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: stopReason,
		})
	}()
	return nil
}

func (h *mockSessionHandle) SteerTurn(_ context.Context, _ adapter.SteerRequest) error { return nil }
func (h *mockSessionHandle) CancelTurn(_ context.Context, _ string) error             { return nil }

func (h *mockSessionHandle) SetModel(_ context.Context, modelID string) error {
	h.mu.Lock()
	h.model = modelID
	h.mu.Unlock()
	return nil
}

func (h *mockSessionHandle) SetReasoningEffort(_ context.Context, effort string) error {
	h.mu.Lock()
	h.effort = effort
	h.mu.Unlock()
	return nil
}

func (h *mockSessionHandle) SetAccessMode(_ context.Context, mode protocol.AccessMode) error {
	h.mu.Lock()
	h.accessMode = mode
	h.mu.Unlock()
	return nil
}

func (h *mockSessionHandle) Close() error {
	h.closed.Store(true)
	h.cancel()
	h.wg.Wait()
	return nil
}

// -----------------------------------------------------------------------------
// Lightweight JSON-RPC 2.0 Stream Client Helper for End-to-End Wire Tests
// -----------------------------------------------------------------------------

type rpcWireFrame struct {
	JSONRPC string             `json:"jsonrpc"`
	ID      *protocol.ID       `json:"id,omitempty"`
	Method  string             `json:"method,omitempty"`
	Params  json.RawMessage    `json:"params,omitempty"`
	Result  json.RawMessage    `json:"result,omitempty"`
	Error   *protocol.RPCError `json:"error,omitempty"`
}

type testRPCClient struct {
	stream  transport.Stream
	writeMu sync.Mutex
	nextID  atomic.Int64

	pendMu  sync.Mutex
	pending map[string]chan rpcWireFrame

	eventsCh  chan protocol.EventEnvelope
	ptyExitCh chan daemon.PTYExitPayload

	doneCh    chan struct{}
	closeOnce sync.Once
}

func newTestRPCClient(stream transport.Stream) *testRPCClient {
	c := &testRPCClient{
		stream:    stream,
		pending:   make(map[string]chan rpcWireFrame),
		eventsCh:  make(chan protocol.EventEnvelope, 256),
		ptyExitCh: make(chan daemon.PTYExitPayload, 16),
		doneCh:    make(chan struct{}),
	}
	go c.readLoop()
	return c
}

func (c *testRPCClient) readLoop() {
	defer func() {
		c.pendMu.Lock()
		for k, ch := range c.pending {
			close(ch)
			delete(c.pending, k)
		}
		c.pendMu.Unlock()
		close(c.doneCh)
	}()

	for {
		raw, err := c.stream.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var frame rpcWireFrame
		if err := json.Unmarshal(raw, &frame); err != nil {
			continue
		}
		if frame.Method != "" && (frame.ID == nil || frame.ID.IsZero()) {
			switch frame.Method {
			case protocol.NotifyEvent:
				var env protocol.EventEnvelope
				if json.Unmarshal(frame.Params, &env) == nil {
					select {
					case c.eventsCh <- env:
					default:
					}
				}
			case protocol.NotifyPTYExit:
				var exit daemon.PTYExitPayload
				if json.Unmarshal(frame.Params, &exit) == nil {
					select {
					case c.ptyExitCh <- exit:
					default:
					}
				}
			}
			continue
		}
		if frame.ID != nil && !frame.ID.IsZero() {
			key := frame.ID.String()
			c.pendMu.Lock()
			ch, ok := c.pending[key]
			if ok {
				delete(c.pending, key)
			}
			c.pendMu.Unlock()
			if ok {
				ch <- frame
			}
		}
	}
}

func (c *testRPCClient) Call(ctx context.Context, method string, params any, out any) error {
	id := protocol.IntID(c.nextID.Add(1))
	req, err := protocol.NewRequest(id, method, params)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}

	respCh := make(chan rpcWireFrame, 1)
	key := id.String()
	c.pendMu.Lock()
	c.pending[key] = respCh
	c.pendMu.Unlock()

	c.writeMu.Lock()
	writeErr := c.stream.WriteFrame(ctx, raw)
	c.writeMu.Unlock()
	if writeErr != nil {
		c.pendMu.Lock()
		delete(c.pending, key)
		c.pendMu.Unlock()
		return writeErr
	}

	select {
	case frame, ok := <-respCh:
		if !ok {
			return errors.New("rpc stream closed before response")
		}
		if frame.Error != nil {
			return frame.Error
		}
		if out != nil && len(bytes.TrimSpace(frame.Result)) > 0 {
			return json.Unmarshal(frame.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.pendMu.Lock()
		delete(c.pending, key)
		c.pendMu.Unlock()
		return ctx.Err()
	}
}

func (c *testRPCClient) WaitForEvent(t *testing.T, timeout time.Duration, pred func(protocol.EventEnvelope) bool) protocol.EventEnvelope {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case env := <-c.eventsCh:
			if pred(env) {
				return env
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for expected event")
			return protocol.EventEnvelope{}
		}
	}
}

func (c *testRPCClient) Close() error {
	var err error
	c.closeOnce.Do(func() {
		err = c.stream.Close()
		<-c.doneCh
	})
	return err
}

// -----------------------------------------------------------------------------
// Shared Test Helpers
// -----------------------------------------------------------------------------

func startTestServer(t *testing.T, cfg daemon.Config) (*daemon.Server, context.CancelFunc) {
	t.Helper()
	if cfg.HomeDir == "" {
		cfg.HomeDir = filepath.Join(t.TempDir(), "skein-home")
	}
	if cfg.LoopbackListen == "" {
		cfg.LoopbackListen = "127.0.0.1:0"
	}

	ctx, cancel := context.WithCancel(context.Background())
	srv, err := daemon.NewServer(ctx, cfg)
	if err != nil {
		cancel()
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		cancel()
		t.Fatalf("Server.Start: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shCancel()
		if err := srv.Shutdown(shCtx); err != nil {
			t.Errorf("Server.Shutdown: %v", err)
		}
	})
	return srv, cancel
}

func dialLocalRPC(t *testing.T, ctx context.Context, srv *daemon.Server, token string) *testRPCClient {
	t.Helper()
	stream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
		Token:       token,
	})
	if err != nil {
		t.Fatalf("LocalDialer.Dial: %v", err)
	}
	cli := newTestRPCClient(stream)
	t.Cleanup(func() { _ = cli.Close() })
	return cli
}

func initGitRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	runGitCmd(t, repo, "init")
	runGitCmd(t, repo, "config", "user.name", "Skein Test")
	runGitCmd(t, repo, "config", "user.email", "test@skein.local")
	runGitCmd(t, repo, "config", "core.autocrlf", "false")

	readme := filepath.Join(repo, "README.md")
	if err := os.WriteFile(readme, []byte("alpha\nbeta\ngamma\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runGitCmd(t, repo, "add", "README.md")
	runGitCmd(t, repo, "commit", "-m", "chore: initial commit")
	runGitCmd(t, repo, "branch", "-M", "main")
	return repo
}

func runGitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed in %q: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func assertRPCErrorCode(t *testing.T, err error, want protocol.ErrorCode) *protocol.RPCError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected RPCError %q, got nil", want)
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr == nil {
		t.Fatalf("expected *protocol.RPCError %q, got %T (%v)", want, err, err)
	}
	if rpcErr.ErrorCode != want {
		t.Fatalf("ErrorCode = %q, want %q (msg=%q args=%+v)", rpcErr.ErrorCode, want, rpcErr.Message, rpcErr.Args)
	}
	return rpcErr
}

// -----------------------------------------------------------------------------
// Tests
// -----------------------------------------------------------------------------

func TestDaemonAuthHandshakePingAndInfo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:       []adapter.Driver{drv},
		WriteEndpoint: true,
	})

	// Verify /healthz returns zero-telemetry handshake metadata.
	healthURL := "http://" + srv.LoopbackAddr() + "/healthz"
	resp, err := http.Get(healthURL)
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	var health protocol.AuthHandshakeResponse
	if decErr := json.NewDecoder(resp.Body).Decode(&health); decErr != nil {
		_ = resp.Body.Close()
		t.Fatalf("decode /healthz: %v", decErr)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !health.ZeroTelemetry || health.SchemaVersion != protocol.SchemaVersion {
		t.Fatalf("unexpected /healthz response: status=%d body=%+v", resp.StatusCode, health)
	}

	// Connect without HTTP Authorization header to test in-band auth gate + auth.handshake.
	cli := dialLocalRPC(t, ctx, srv, "")

	var pingRes map[string]any
	err = cli.Call(ctx, protocol.MethodDaemonPing, nil, &pingRes)
	assertRPCErrorCode(t, err, protocol.ErrUnauthorized)

	var hsRes protocol.AuthHandshakeResponse
	err = cli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         "wrong-token",
		ClientName:    "test-client",
		ClientVersion: "0.1.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hsRes)
	assertRPCErrorCode(t, err, protocol.ErrUnauthorized)

	if err := cli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         srv.LocalToken(),
		ClientName:    "test-client",
		ClientVersion: "0.1.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hsRes); err != nil {
		t.Fatalf("auth.handshake: %v", err)
	}
	if !hsRes.ZeroTelemetry || hsRes.HostID != "local" || len(hsRes.Harnesses) != 1 || !hsRes.Harnesses[0].Available {
		t.Fatalf("unexpected auth.handshake response: %+v", hsRes)
	}

	if err := cli.Call(ctx, protocol.MethodDaemonPing, nil, &pingRes); err != nil {
		t.Fatalf("daemon.ping: %v", err)
	}
	if pong, _ := pingRes["pong"].(bool); !pong {
		t.Fatalf("expected pong=true, got %+v", pingRes)
	}

	var info protocol.HostInfo
	if err := cli.Call(ctx, protocol.MethodDaemonInfo, nil, &info); err != nil {
		t.Fatalf("daemon.info: %v", err)
	}
	if info.Mode != protocol.TransportLocal || !info.ZeroTelemetry || !info.Connected || info.Address != srv.LoopbackWSURL() {
		t.Fatalf("unexpected daemon.info: %+v", info)
	}
}

func TestDaemonProjectAndWorktreeLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	repo := initGitRepo(t)

	// 1. project.open
	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: repo,
		Name: "demo-repo",
	}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	if openRes.ID == "" || openRes.DefaultBranch != "main" || len(openRes.Worktrees) != 1 {
		t.Fatalf("unexpected project.open result: %+v", openRes)
	}

	// 2. worktree.create (native worktree_dir/base_ref AND client.Pool path/base_branch compatibility)
	wt1Dir := filepath.Join(t.TempDir(), "wt-one")
	var wt1 protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID:   openRes.ID,
		WorktreeDir: wt1Dir,
		Branch:      "feat/one",
		BaseRef:     "main",
	}, &wt1); err != nil {
		t.Fatalf("worktree.create (worktree_dir/base_ref): %v", err)
	}
	if wt1.Branch != "feat/one" || wt1.BaseBranch != "main" {
		t.Fatalf("unexpected wt1: %+v", wt1)
	}

	wt2Dir := filepath.Join(t.TempDir(), "wt-two")
	var wt2 protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, map[string]any{
		"project_id":  openRes.ID,
		"path":        wt2Dir,
		"name":        "custom-wt2",
		"branch":      "feat/two",
		"base_branch": "main",
	}, &wt2); err != nil {
		t.Fatalf("worktree.create (path/base_branch): %v", err)
	}
	if wt2.Branch != "feat/two" || wt2.BaseBranch != "main" || wt2.Name != "custom-wt2" {
		t.Fatalf("unexpected wt2: %+v", wt2)
	}
	if _, err := os.Stat(wt2.Path); err != nil {
		t.Fatalf("expected wt2 directory %q to exist: %v", wt2.Path, err)
	}

	// 3. worktree.list
	var wtList []protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeList, daemon.ProjectIDParams{ProjectID: openRes.ID}, &wtList); err != nil {
		t.Fatalf("worktree.list: %v", err)
	}
	if len(wtList) != 3 {
		t.Fatalf("expected 3 worktrees, got %d (%+v)", len(wtList), wtList)
	}

	// 4. worktree.diff -> worktree.revert_hunk -> worktree.apply_hunk
	wt1Readme := filepath.Join(wt1.Path, "README.md")
	if err := os.WriteFile(wt1Readme, []byte("alpha\nbeta-edited\ngamma\n"), 0o644); err != nil {
		t.Fatalf("edit wt1 README.md: %v", err)
	}

	var diffRes protocol.DiffUpdatedPayload
	if err := cli.Call(ctx, protocol.MethodWorktreeDiff, daemon.WorktreeDiffParams{WorktreeID: wt1.ID}, &diffRes); err != nil {
		t.Fatalf("worktree.diff: %v", err)
	}
	if diffRes.TotalAdditions != 1 || diffRes.TotalDeletions != 1 || !strings.Contains(diffRes.Patch, "+beta-edited") {
		t.Fatalf("unexpected diff: %+v", diffRes)
	}

	var revertedDiff protocol.DiffUpdatedPayload
	if err := cli.Call(ctx, protocol.MethodWorktreeRevertHunk, daemon.WorktreeHunkParams{
		WorktreeID: wt1.ID,
		Patch:      diffRes.Patch,
	}, &revertedDiff); err != nil {
		t.Fatalf("worktree.revert_hunk: %v", err)
	}
	if revertedDiff.Patch != "" || revertedDiff.TotalAdditions != 0 || revertedDiff.TotalDeletions != 0 {
		t.Fatalf("expected clean diff after revert_hunk, got %+v", revertedDiff)
	}
	afterRevertBytes, _ := os.ReadFile(wt1Readme)
	gotAfterRevert := strings.ReplaceAll(string(afterRevertBytes), "\r\n", "\n")
	if gotAfterRevert != "alpha\nbeta\ngamma\n" {
		t.Fatalf("unexpected file content after revert_hunk: %q", string(afterRevertBytes))
	}

	var reappliedDiff protocol.DiffUpdatedPayload
	if err := cli.Call(ctx, protocol.MethodWorktreeApplyHunk, daemon.WorktreeHunkParams{
		WorktreeID: wt1.ID,
		Patch:      diffRes.Patch,
	}, &reappliedDiff); err != nil {
		t.Fatalf("worktree.apply_hunk: %v", err)
	}
	if reappliedDiff.TotalAdditions != 1 || reappliedDiff.TotalDeletions != 1 {
		t.Fatalf("expected +1/-1 after apply_hunk, got %+v", reappliedDiff)
	}

	// 5. Commit wt1 and squash merge into main.
	runGitCmd(t, wt1.Path, "add", "README.md")
	runGitCmd(t, wt1.Path, "commit", "-m", "feat(wt1): edit beta line")

	var mergeRes map[string]any
	if err := cli.Call(ctx, protocol.MethodWorktreeMerge, daemon.WorktreeMergeParams{
		WorktreeID:    wt1.ID,
		Strategy:      "squash",
		CommitMessage: "feat(wt1): squash beta edit into main",
	}, &mergeRes); err != nil {
		t.Fatalf("worktree.merge squash: %v", err)
	}
	if merged, _ := mergeRes["merged"].(bool); !merged {
		t.Fatalf("expected merged=true, got %+v", mergeRes)
	}
	mainReadmeBytes, _ := os.ReadFile(filepath.Join(repo, "README.md"))
	gotMainReadme := strings.ReplaceAll(string(mainReadmeBytes), "\r\n", "\n")
	if gotMainReadme != "alpha\nbeta-edited\ngamma\n" {
		t.Fatalf("main README.md after squash merge = %q", string(mainReadmeBytes))
	}
	if mergeCommits := runGitCmd(t, repo, "rev-list", "--count", "--merges", "main"); mergeCommits != "0" {
		t.Fatalf("expected linear history (0 merge commits), got %s", mergeCommits)
	}

	// 6. Conflict & atomic rollback check: conflicting commits on main & feat/two.
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("alpha\nbeta-main-conflict\ngamma\n"), 0o644); err != nil {
		t.Fatalf("write conflicting main README.md: %v", err)
	}
	runGitCmd(t, repo, "add", "README.md")
	runGitCmd(t, repo, "commit", "-m", "chore(main): conflicting change")
	mainHeadBefore := runGitCmd(t, repo, "rev-parse", "refs/heads/main")

	if err := os.WriteFile(filepath.Join(wt2.Path, "README.md"), []byte("alpha\nbeta-wt2-conflict\ngamma\n"), 0o644); err != nil {
		t.Fatalf("write conflicting wt2 README.md: %v", err)
	}
	runGitCmd(t, wt2.Path, "add", "README.md")
	runGitCmd(t, wt2.Path, "commit", "-m", "feat(wt2): conflicting change")

	err := cli.Call(ctx, protocol.MethodWorktreeMerge, daemon.WorktreeMergeParams{
		WorktreeID:    wt2.ID,
		Strategy:      "squash",
		CommitMessage: "feat(wt2): should rollback on conflict",
	}, nil)
	rpcErr := assertRPCErrorCode(t, err, protocol.ErrWorktreeConflict)
	rawFiles, _ := rpcErr.Args["conflicted_files"].([]any)
	foundConflictFile := false
	for _, f := range rawFiles {
		if fmt.Sprint(f) == "README.md" {
			foundConflictFile = true
		}
	}
	if !foundConflictFile {
		t.Fatalf("expected README.md in conflicted_files, got %+v", rpcErr.Args)
	}
	if status := runGitCmd(t, repo, "status", "--porcelain"); status != "" {
		t.Fatalf("expected clean target tree after rollback, got:\n%s", status)
	}
	if mainHeadAfter := runGitCmd(t, repo, "rev-parse", "refs/heads/main"); mainHeadAfter != mainHeadBefore {
		t.Fatalf("expected main HEAD unchanged (%s), got %s", mainHeadBefore, mainHeadAfter)
	}

	// 7. worktree.remove with active agent session & active PTY inside wt2.Path.
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		WorktreeID: wt2.ID,
		Title:      "wt2-session",
		Harness:    protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create in wt2: %v", err)
	}

	var ptyOpen protocol.PTYOpenResult
	if err := cli.Call(ctx, protocol.MethodPTYOpen, protocol.PTYOpenParams{
		WorktreeID: wt2.ID,
		Cols:       80,
		Rows:       24,
	}, &ptyOpen); err != nil {
		t.Fatalf("pty.open in wt2: %v", err)
	}

	// Bridge /ws/pty/{pty_id} so PTY output drains and verify removal tears down both session & PTY cleanly.
	ptyWSURL := "ws://" + srv.LoopbackAddr() + ptyOpen.WSPath
	ptyWS, _, err := websocket.Dial(ctx, ptyWSURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + srv.LocalToken()}},
	})
	if err != nil {
		t.Fatalf("dial PTY WS before worktree.remove: %v", err)
	}
	ptyWSDone := make(chan struct{})
	go func() {
		defer close(ptyWSDone)
		for {
			if _, _, rErr := ptyWS.Read(context.Background()); rErr != nil {
				return
			}
		}
	}()
	time.Sleep(250 * time.Millisecond)

	var rmRes map[string]bool
	if err := cli.Call(ctx, protocol.MethodWorktreeRemove, daemon.WorktreeRemoveParams{
		ProjectID:    openRes.ID,
		WorktreeID:   wt2.ID,
		DeleteBranch: true,
	}, &rmRes); err != nil {
		t.Fatalf("worktree.remove: %v", err)
	}
	if !rmRes["ok"] {
		t.Fatalf("expected ok=true from worktree.remove, got %+v", rmRes)
	}

	handles := drv.Handles()
	if len(handles) != 1 || !handles[0].closed.Load() {
		t.Fatalf("expected active session handle in wt2 to be closed by OnBeforeRemove")
	}
	if _, statErr := os.Stat(wt2.Path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected wt2 directory %q to be deleted, stat err=%v", wt2.Path, statErr)
	}

	select {
	case <-ptyWSDone:
	case <-time.After(3 * time.Second):
		_ = ptyWS.CloseNow()
		t.Fatal("expected PTY WebSocket to close when OnBeforeRemove closed the PTY")
	}
}

func TestDaemonSessionCRUDAndTurnApprovalReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// 1. session.create
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		Title:      "initial-thread",
		Harness:    protocol.HarnessCodex,
		Model:      "gpt-5-codex",
		AccessMode: protocol.AccessAsk,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	if sess.ID == "" || !sess.Capabilities.CanFork {
		t.Fatalf("unexpected session.create result: %+v", sess)
	}

	// 2. session.list & session.get
	var sessList []protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionList, daemon.SessionListParams{ProjectID: openRes.ID}, &sessList); err != nil {
		t.Fatalf("session.list: %v", err)
	}
	if len(sessList) != 1 || sessList[0].ID != sess.ID {
		t.Fatalf("unexpected session.list: %+v", sessList)
	}

	var gotSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionGet, daemon.SessionIDParams{SessionID: sess.ID}, &gotSess); err != nil {
		t.Fatalf("session.get: %v", err)
	}
	if gotSess.ID != sess.ID || gotSess.Title != "initial-thread" {
		t.Fatalf("unexpected session.get: %+v", gotSess)
	}

	// 3. session.rename, session.set_model, session.set_access_mode
	var renamed protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionRename, daemon.SessionRenameParams{
		SessionID: sess.ID,
		Title:     "renamed-thread",
	}, &renamed); err != nil {
		t.Fatalf("session.rename: %v", err)
	}
	if renamed.Title != "renamed-thread" {
		t.Fatalf("unexpected renamed title: %+v", renamed)
	}

	var modelUpdated protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetModel, daemon.SessionSetModelParams{
		SessionID: sess.ID,
		Model:     "o4-mini",
	}, &modelUpdated); err != nil {
		t.Fatalf("session.set_model: %v", err)
	}
	if modelUpdated.Model != "o4-mini" {
		t.Fatalf("unexpected model after set_model: %+v", modelUpdated)
	}

	var modeUpdated protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetAccessMode, daemon.SessionSetAccessModeParams{
		SessionID:  sess.ID,
		AccessMode: protocol.AccessAutoEdit,
	}, &modeUpdated); err != nil {
		t.Fatalf("session.set_access_mode: %v", err)
	}
	if modeUpdated.AccessMode != protocol.AccessAutoEdit {
		t.Fatalf("unexpected access_mode after set_access_mode: %+v", modeUpdated)
	}

	// 4. events.subscribe -> turn.start (preserving client_msg_id) -> approval.list -> approval.respond -> turn.completed
	var subRes daemon.SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sess.ID},
	}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}
	preTurnSeq := subRes.CurrentSeq

	const clientMsgID = "cmsg-e2e-turn-001"
	var turnRes daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "run diagnostic",
		},
		ClientMsgID: clientMsgID,
	}, &turnRes); err != nil {
		t.Fatalf("turn.start: %v", err)
	}
	if turnRes.TurnID == "" || turnRes.ClientMsgID != clientMsgID {
		t.Fatalf("unexpected turn.start result: %+v", turnRes)
	}

	startedEnv := cli.WaitForEvent(t, 5*time.Second, func(e protocol.EventEnvelope) bool {
		return e.Type == protocol.EventTurnStarted
	})
	var startedPayload map[string]any
	if err := json.Unmarshal(startedEnv.Payload, &startedPayload); err != nil {
		t.Fatalf("unmarshal turn.started payload: %v", err)
	}
	if startedPayload["client_msg_id"] != clientMsgID {
		t.Fatalf("expected client_msg_id=%q in EventTurnStarted payload, got %+v", clientMsgID, startedPayload)
	}

	aprEnv := cli.WaitForEvent(t, 5*time.Second, func(e protocol.EventEnvelope) bool {
		return e.Type == protocol.EventApprovalRequested
	})
	var aprReq protocol.ApprovalRequest
	if err := json.Unmarshal(aprEnv.Payload, &aprReq); err != nil {
		t.Fatalf("unmarshal approval.requested: %v", err)
	}

	// Verify session.digest reflects pending approval & waiting_approval status.
	var digest protocol.SessionDigest
	if err := cli.Call(ctx, protocol.MethodSessionDigest, daemon.SessionIDParams{SessionID: sess.ID}, &digest); err != nil {
		t.Fatalf("session.digest: %v", err)
	}
	if digest.Status != protocol.SessionWaitingApproval || digest.PendingApproval == nil || digest.PendingApproval.ApprovalID != aprReq.ApprovalID {
		t.Fatalf("unexpected session.digest while awaiting approval: %+v", digest)
	}

	// approval.list
	var pendingApprovals []protocol.ApprovalRequest
	if err := cli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sess.ID}, &pendingApprovals); err != nil {
		t.Fatalf("approval.list: %v", err)
	}
	if len(pendingApprovals) != 1 || pendingApprovals[0].ApprovalID != aprReq.ApprovalID {
		t.Fatalf("unexpected approval.list: %+v", pendingApprovals)
	}

	// approval.respond
	var resolved protocol.ApprovalResolution
	if err := cli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: aprReq.ApprovalID,
		SessionID:  sess.ID,
		Decision:   protocol.DecisionApproveOnce,
	}, &resolved); err != nil {
		t.Fatalf("approval.respond: %v", err)
	}
	if resolved.Decision != protocol.DecisionApproveOnce {
		t.Fatalf("unexpected approval.respond result: %+v", resolved)
	}

	completedEnv := cli.WaitForEvent(t, 5*time.Second, func(e protocol.EventEnvelope) bool {
		return e.Type == protocol.EventTurnCompleted
	})
	if completedEnv.TurnID != turnRes.TurnID {
		t.Fatalf("EventTurnCompleted turn_id=%q, want %q", completedEnv.TurnID, turnRes.TurnID)
	}

	// 5. session.fork & session.archive
	var forked protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionFork, daemon.SessionForkParams{
		SessionID: sess.ID,
		Title:     "forked-thread",
	}, &forked); err != nil {
		t.Fatalf("session.fork: %v", err)
	}
	if forked.ParentSessionID != sess.ID || forked.Title != "forked-thread" {
		t.Fatalf("unexpected session.fork result: %+v", forked)
	}
	handles := drv.Handles()
	if len(handles) != 2 {
		t.Fatalf("expected 2 handles after session.fork, got %d", len(handles))
	}
	parentHandle, forkHandle := handles[0], handles[1]
	if forkHandle.cfg.SessionID != forked.ID ||
		forkHandle.cfg.ForkSourceToken != parentHandle.ResumeToken() ||
		forkHandle.cfg.ResumeToken != "" ||
		forkHandle.ResumeToken() == "" ||
		forkHandle.ResumeToken() == parentHandle.ResumeToken() {
		t.Fatalf("unexpected native fork wiring: parentTok=%q forkCfg=%+v forkTok=%q",
			parentHandle.ResumeToken(), forkHandle.cfg, forkHandle.ResumeToken())
	}

	if err := cli.Call(ctx, protocol.MethodSessionArchive, daemon.SessionArchiveParams{
		SessionID: forked.ID,
	}, nil); err != nil {
		t.Fatalf("session.archive: %v", err)
	}

	var activeList []protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionList, daemon.SessionListParams{ProjectID: openRes.ID, IncludeArchived: false}, &activeList); err != nil {
		t.Fatalf("session.list active: %v", err)
	}
	if len(activeList) != 1 || activeList[0].ID != sess.ID {
		t.Fatalf("expected archived session excluded, got %+v", activeList)
	}

	var allList []protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionList, daemon.SessionListParams{ProjectID: openRes.ID, IncludeArchived: true}, &allList); err != nil {
		t.Fatalf("session.list include_archived: %v", err)
	}
	if len(allList) != 2 {
		t.Fatalf("expected 2 sessions with include_archived=true, got %d", len(allList))
	}

	// 6. Reconnect & events.replay(after_seq) gapless catch-up.
	_ = cli.Close()
	cli2 := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	var replay protocol.ReplayEventsResult
	if err := cli2.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID: sess.ID,
		AfterSeq:  preTurnSeq,
		Limit:     100,
	}, &replay); err != nil {
		t.Fatalf("events.replay: %v", err)
	}

	var gotTypes []protocol.EventType
	var prevSeq uint64 = preTurnSeq
	var foundClientMsgID bool
	for _, ev := range replay.Events {
		if ev.Seq <= prevSeq {
			t.Fatalf("non-monotonic replay seq: prev=%d cur=%d", prevSeq, ev.Seq)
		}
		prevSeq = ev.Seq
		gotTypes = append(gotTypes, ev.Type)
		if ev.Type == protocol.EventTurnStarted {
			var p map[string]any
			_ = json.Unmarshal(ev.Payload, &p)
			if p["client_msg_id"] == clientMsgID {
				foundClientMsgID = true
			}
		}
	}
	if !foundClientMsgID {
		t.Fatalf("replayed EventTurnStarted missing client_msg_id %q", clientMsgID)
	}
	for _, wantTyp := range []protocol.EventType{
		protocol.EventTurnStarted,
		protocol.EventApprovalRequested,
		protocol.EventApprovalResolved,
		protocol.EventTurnCompleted,
	} {
		if !slices.Contains(gotTypes, wantTyp) {
			t.Fatalf("replay missing event type %q; got %v", wantTyp, gotTypes)
		}
	}
}

func TestDaemonPTYWebSocketLiveRoundtrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	srv, _ := startTestServer(t, daemon.Config{})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	cmd := "/bin/sh"
	if runtime.GOOS == "windows" {
		cmd = "cmd.exe"
	}

	var ptyOpen protocol.PTYOpenResult
	if err := cli.Call(ctx, protocol.MethodPTYOpen, protocol.PTYOpenParams{
		Cwd:     t.TempDir(),
		Command: cmd,
		Env: map[string]string{
			"SKEIN_WS_PTY_TOKEN": "ws_pty_ok_99",
		},
		Cols: 80,
		Rows: 24,
	}, &ptyOpen); err != nil {
		t.Fatalf("pty.open: %v", err)
	}
	if ptyOpen.PTYID == "" || !strings.HasPrefix(ptyOpen.WSPath, "/ws/pty/") {
		t.Fatalf("unexpected pty.open result: %+v", ptyOpen)
	}

	ptyURL := "ws://" + srv.LoopbackAddr() + ptyOpen.WSPath
	wsConn, _, err := websocket.Dial(ctx, ptyURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + srv.LocalToken()}},
	})
	if err != nil {
		t.Fatalf("dial /ws/pty: %v", err)
	}
	defer func() { _ = wsConn.CloseNow() }()

	if err := cli.Call(ctx, protocol.MethodPTYResize, protocol.PTYResizeParams{
		PTYID: ptyOpen.PTYID,
		Cols:  120,
		Rows:  36,
	}, nil); err != nil {
		t.Fatalf("pty.resize: %v", err)
	}

	echoCmd := "echo WS_MARK_${SKEIN_WS_PTY_TOKEN}\n"
	if runtime.GOOS == "windows" {
		echoCmd = "echo WS_MARK_%SKEIN_WS_PTY_TOKEN%\r\n"
	}
	if err := wsConn.Write(ctx, websocket.MessageBinary, []byte(echoCmd)); err != nil {
		t.Fatalf("write binary PTY input: %v", err)
	}

	var outBuf bytes.Buffer
	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		for {
			msgType, data, rErr := wsConn.Read(ctx)
			if rErr != nil {
				return
			}
			if msgType == websocket.MessageBinary {
				outBuf.Write(data)
				if strings.Contains(outBuf.String(), "WS_MARK_ws_pty_ok_99") {
					return
				}
			}
		}
	}()

	select {
	case <-outDone:
		if !strings.Contains(outBuf.String(), "WS_MARK_ws_pty_ok_99") {
			t.Fatalf("expected marker in PTY WS stream, got %q", outBuf.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for PTY WS echo output, got %q", outBuf.String())
	}

	var closeRes map[string]bool
	if err := cli.Call(ctx, protocol.MethodPTYClose, daemon.PTYCloseParams{PTYID: ptyOpen.PTYID}, &closeRes); err != nil {
		t.Fatalf("pty.close: %v", err)
	}
	if !closeRes["ok"] {
		t.Fatalf("expected ok=true from pty.close, got %+v", closeRes)
	}
}

func TestDaemonWSSPairingRevocationAndE2EERelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	hub := relay.NewHub(8)
	relaySrv := httptest.NewServer(relay.NewWSHandler(hub))
	defer relaySrv.Close()
	relayWSURL := "ws" + strings.TrimPrefix(relaySrv.URL, "http")

	srv, _ := startTestServer(t, daemon.Config{
		HostID:        "host-test",
		HostName:      "workstation",
		WSSListen:     "127.0.0.1:0",
		RelayURL:      relayWSURL,
		RelayAutoBind: true,
	})

	localCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	// Wait for outbound E2EE Relay host route binding on hub.
	bindDeadline := time.Now().Add(5 * time.Second)
	for hub.ActiveRoutes() < 1 {
		if time.Now().After(bindDeadline) {
			t.Fatal("timed out waiting for daemon outbound relay bind")
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 1. auth.pair_invite
	var bundle protocol.PairingBundle
	if err := localCli.Call(ctx, daemon.MethodAuthPairInvite, nil, &bundle); err != nil {
		t.Fatalf("auth.pair_invite: %v", err)
	}
	if !strings.HasPrefix(bundle.OneTimeCode, "SKN-") ||
		bundle.WSSURL == "" ||
		!strings.HasPrefix(bundle.CertFingerprintSHA256, "sha256:") ||
		bundle.Relay == nil ||
		bundle.Relay.RouteID == "" ||
		bundle.Relay.HostPublicKeyX25519 == "" {
		t.Fatalf("incomplete PairingBundle: %+v", bundle)
	}

	// 2. Verify mismatched Ed25519 cert pin is rejected by WSSDialer.
	wssDialer := transport.NewWSSDialer()
	_, badPinErr := wssDialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "host-test",
		PrimaryMode:           protocol.TransportWSS,
		Address:               bundle.WSSURL,
		CertFingerprintSHA256: "sha256:" + strings.Repeat("00", 32),
	})
	assertRPCErrorCode(t, badPinErr, protocol.ErrCertFingerprintMismatch)

	// 3. Pinned TLS 1.3 WSS dial + auth.pair + auth.handshake + daemon.ping.
	wssStream, err := wssDialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "host-test",
		PrimaryMode:           protocol.TransportWSS,
		Address:               bundle.WSSURL,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	})
	if err != nil {
		t.Fatalf("WSSDialer.Dial: %v", err)
	}
	wssCli := newTestRPCClient(wssStream)
	defer func() { _ = wssCli.Close() }()

	var pairResp1 protocol.PairExchangeResponse
	if err := wssCli.Call(ctx, protocol.MethodAuthPair, protocol.PairExchangeRequest{
		ClientName:            "ipad-pro",
		ClientPlatform:        "ios",
		OneTimeCode:           bundle.OneTimeCode,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	}, &pairResp1); err != nil {
		t.Fatalf("auth.pair over WSS: %v", err)
	}
	if pairResp1.AccessToken == "" || pairResp1.HostName != "workstation" {
		t.Fatalf("unexpected PairExchangeResponse: %+v", pairResp1)
	}

	var hsResp protocol.AuthHandshakeResponse
	if err := wssCli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         pairResp1.AccessToken,
		ClientName:    "ipad-pro",
		ClientVersion: "1.0.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hsResp); err != nil {
		t.Fatalf("auth.handshake over WSS: %v", err)
	}

	var pingRes map[string]any
	if err := wssCli.Call(ctx, protocol.MethodDaemonPing, nil, &pingRes); err != nil {
		t.Fatalf("daemon.ping over WSS: %v", err)
	}

	// Single-use code must fail if replayed.
	replayErr := wssCli.Call(ctx, protocol.MethodAuthPair, protocol.PairExchangeRequest{
		ClientName:            "replay-bot",
		ClientPlatform:        "linux",
		OneTimeCode:           bundle.OneTimeCode,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	}, nil)
	assertRPCErrorCode(t, replayErr, protocol.ErrPairingExpired)
	_ = wssCli.Close()

	// 4. Connect over outbound E2EE Relay stream using paired token.
	relayStream, err := transport.NewRelayDialer().Dial(ctx, transport.EndpointConfig{
		HostID:        "host-test",
		PrimaryMode:   protocol.TransportRelay,
		RelayFallback: bundle.Relay,
	})
	if err != nil {
		t.Fatalf("RelayDialer.Dial: %v", err)
	}
	relayCli := newTestRPCClient(relayStream)

	if err := relayCli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         pairResp1.AccessToken,
		ClientName:    "ipad-pro",
		ClientVersion: "1.0.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hsResp); err != nil {
		_ = relayCli.Close()
		t.Fatalf("auth.handshake over E2EE Relay: %v", err)
	}

	var relayInfo protocol.HostInfo
	if err := relayCli.Call(ctx, protocol.MethodDaemonInfo, nil, &relayInfo); err != nil {
		_ = relayCli.Close()
		t.Fatalf("daemon.info over E2EE Relay: %v", err)
	}
	if relayInfo.Mode != protocol.TransportRelay || !relayInfo.ZeroTelemetry {
		_ = relayCli.Close()
		t.Fatalf("unexpected daemon.info over Relay: %+v", relayInfo)
	}
	_ = relayCli.Close()

	// 5. Create a second invite and pair directly over E2EE Relay (verifying re-bind + MethodAuthPair on Relay).
	var bundle2 protocol.PairingBundle
	if err := localCli.Call(ctx, daemon.MethodAuthPairInvite, nil, &bundle2); err != nil {
		t.Fatalf("auth.pair_invite #2: %v", err)
	}

	var relayStream2 transport.Stream
	rebindDeadline := time.Now().Add(5 * time.Second)
	for {
		relayStream2, err = transport.NewRelayDialer().Dial(ctx, transport.EndpointConfig{
			HostID:        "host-test",
			PrimaryMode:   protocol.TransportRelay,
			RelayFallback: bundle2.Relay,
		})
		if err == nil {
			break
		}
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) && rpcErr.ErrorCode == protocol.ErrRelayRouteNotFound && time.Now().Before(rebindDeadline) {
			time.Sleep(25 * time.Millisecond)
			continue
		}
		t.Fatalf("RelayDialer.Dial #2: %v", err)
	}
	relayCli2 := newTestRPCClient(relayStream2)
	var pairResp2 protocol.PairExchangeResponse
	if err := relayCli2.Call(ctx, protocol.MethodAuthPair, protocol.PairExchangeRequest{
		ClientName:            "android-phone",
		ClientPlatform:        "android",
		OneTimeCode:           bundle2.OneTimeCode,
		CertFingerprintSHA256: bundle2.CertFingerprintSHA256,
	}, &pairResp2); err != nil {
		_ = relayCli2.Close()
		t.Fatalf("auth.pair over E2EE Relay: %v", err)
	}
	_ = relayCli2.Close()

	// 6. auth.paired_list, alias auth.paired_clients, auth.paired_revoke, and alias auth.revoke_client.
	var paired1 []pairmodel.PairedClient
	if err := localCli.Call(ctx, daemon.MethodAuthPairedList, nil, &paired1); err != nil {
		t.Fatalf("auth.paired_list: %v", err)
	}
	if len(paired1) != 2 {
		t.Fatalf("expected 2 paired clients, got %+v", paired1)
	}

	var pairedAlias []pairmodel.PairedClient
	if err := localCli.Call(ctx, daemon.MethodAuthPairedClients, nil, &pairedAlias); err != nil {
		t.Fatalf("auth.paired_clients alias: %v", err)
	}
	if len(pairedAlias) != 2 {
		t.Fatalf("expected 2 paired clients from alias, got %+v", pairedAlias)
	}

	var idByName = make(map[string]string, 2)
	for _, pc := range paired1 {
		idByName[pc.ClientName] = pc.ID
		if pc.Revoked {
			t.Fatalf("expected newly paired client %+v to not be revoked", pc)
		}
	}

	// Revoke first using auth.paired_revoke + client_id.
	if err := localCli.Call(ctx, daemon.MethodAuthPairedRevoke, daemon.PairedRevokeParams{
		ClientID: idByName["ipad-pro"],
	}, nil); err != nil {
		t.Fatalf("auth.paired_revoke: %v", err)
	}

	// Revoke second using alias auth.revoke_client + id compatibility field.
	if err := localCli.Call(ctx, daemon.MethodAuthRevokeClient, map[string]any{
		"id": idByName["android-phone"],
	}, nil); err != nil {
		t.Fatalf("auth.revoke_client alias: %v", err)
	}

	var pairedAfter []pairmodel.PairedClient
	if err := localCli.Call(ctx, daemon.MethodAuthPairedList, nil, &pairedAfter); err != nil {
		t.Fatalf("auth.paired_list after revoke: %v", err)
	}
	for _, pc := range pairedAfter {
		if !pc.Revoked {
			t.Fatalf("expected client %q to be revoked, got %+v", pc.ClientName, pc)
		}
	}

	// Revoked tokens must be rejected on subsequent WSS connections.
	_, revErr := wssDialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "host-test",
		PrimaryMode:           protocol.TransportWSS,
		Address:               bundle.WSSURL,
		Token:                 pairResp1.AccessToken,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	})
	assertRPCErrorCode(t, revErr, protocol.ErrUnauthorized)
}

// -----------------------------------------------------------------------------
// Persistence Rollback Regression Tests (Defects #5 & #6)
// -----------------------------------------------------------------------------

func openFileTestStoreWithFaultDB(t *testing.T) (*store.Store, *sql.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "rollback-regression.db")
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("store.Open(%q): %v", dbPath, err)
	}
	faultDB, err := sql.Open("sqlite", dbPath+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		_ = st.Close()
		t.Fatalf("sql.Open faultDB: %v", err)
	}
	faultDB.SetMaxOpenConns(1)
	faultDB.SetMaxIdleConns(1)
	if _, pErr := faultDB.Exec("PRAGMA busy_timeout = 5000;"); pErr != nil {
		_ = faultDB.Close()
		_ = st.Close()
		t.Fatalf("faultDB pragma busy_timeout: %v", pErr)
	}

	t.Cleanup(func() { _ = st.Close() })
	t.Cleanup(func() { _ = faultDB.Close() })
	return st, faultDB
}

func execSQL(t *testing.T, db *sql.DB, stmt string) {
	t.Helper()
	if _, err := db.Exec(stmt); err != nil {
		t.Fatalf("exec SQL %q: %v", stmt, err)
	}
}

func installEventInsertFailTrigger(t *testing.T, db *sql.DB, triggerName string, eventType protocol.EventType) {
	t.Helper()
	stmt := fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON session_events
WHEN NEW.event_type = '%s'
BEGIN
	SELECT RAISE(ABORT, 'injected failure for %s');
END;`, triggerName, string(eventType), string(eventType))
	execSQL(t, db, stmt)
}

func dropTrigger(t *testing.T, db *sql.DB, triggerName string) {
	t.Helper()
	execSQL(t, db, fmt.Sprintf("DROP TRIGGER IF EXISTS %s;", triggerName))
}

func waitForCondition(t *testing.T, timeout time.Duration, desc string, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

type faultDriver struct {
	kind protocol.HarnessKind

	mu           sync.Mutex
	startErr     error
	attemptedIDs []string
	handles      []*faultSessionHandle

	emitTurnStartedOnStart bool
	emitTurnSteeredOnSteer bool
	emitDeltaOnStart       bool
	holdTurn               bool
	cancelErr              error
}

func newFaultDriver(kind protocol.HarnessKind) *faultDriver {
	return &faultDriver{kind: kind}
}

func (d *faultDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *faultDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "Fault " + string(d.kind),
		Available:   true,
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanFork:             true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

func (d *faultDriver) SetStartError(err error) {
	d.mu.Lock()
	d.startErr = err
	d.mu.Unlock()
}

func (d *faultDriver) ConfigureNext(emitTurnStarted, emitTurnSteered, emitDelta, holdTurn bool, cancelErr error) {
	d.mu.Lock()
	d.emitTurnStartedOnStart = emitTurnStarted
	d.emitTurnSteeredOnSteer = emitTurnSteered
	d.emitDeltaOnStart = emitDelta
	d.holdTurn = holdTurn
	d.cancelErr = cancelErr
	d.mu.Unlock()
}

func (d *faultDriver) LastAttemptedID() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.attemptedIDs) == 0 {
		return ""
	}
	return d.attemptedIDs[len(d.attemptedIDs)-1]
}

func (d *faultDriver) Handles() []*faultSessionHandle {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.handles)
}

func (d *faultDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	d.mu.Lock()
	d.attemptedIDs = append(d.attemptedIDs, cfg.SessionID)
	if d.startErr != nil {
		err := d.startErr
		d.mu.Unlock()
		return nil, err
	}
	sessCtx, sessCancel := context.WithCancel(context.Background())
	h := &faultSessionHandle{
		kind:                   d.kind,
		cfg:                    cfg,
		resumeToken:            "rtok_" + cfg.SessionID,
		sessCtx:                sessCtx,
		sessCancel:             sessCancel,
		emitTurnStartedOnStart: d.emitTurnStartedOnStart,
		emitTurnSteeredOnSteer: d.emitTurnSteeredOnSteer,
		emitDeltaOnStart:       d.emitDeltaOnStart,
		holdTurn:               d.holdTurn,
		cancelErr:              d.cancelErr,
		turnCancels:            make(map[string]context.CancelFunc),
		turnReleases:           make(map[string]chan struct{}),
	}
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

type faultSessionHandle struct {
	kind        protocol.HarnessKind
	cfg         adapter.SessionConfig
	resumeToken string

	sessCtx    context.Context
	sessCancel context.CancelFunc
	wg         sync.WaitGroup

	closeCount  atomic.Int32
	cancelCalls atomic.Int32
	steerCalls  atomic.Int32

	mu                     sync.Mutex
	emitTurnStartedOnStart bool
	emitTurnSteeredOnSteer bool
	emitDeltaOnStart       bool
	holdTurn               bool
	cancelErr              error
	turnCancels            map[string]context.CancelFunc
	turnReleases           map[string]chan struct{}
}

var (
	_ adapter.SessionHandle       = (*faultSessionHandle)(nil)
	_ adapter.ResumeTokenProvider = (*faultSessionHandle)(nil)
)

func (h *faultSessionHandle) Kind() protocol.HarnessKind { return h.kind }

func (h *faultSessionHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            true,
		CanFork:             true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func (h *faultSessionHandle) ResumeToken() string { return h.resumeToken }

func (h *faultSessionHandle) Configure(emitTurnStarted, emitTurnSteered, emitDelta, holdTurn bool, cancelErr error) {
	h.mu.Lock()
	h.emitTurnStartedOnStart = emitTurnStarted
	h.emitTurnSteeredOnSteer = emitTurnSteered
	h.emitDeltaOnStart = emitDelta
	h.holdTurn = holdTurn
	h.cancelErr = cancelErr
	h.mu.Unlock()
}

func (h *faultSessionHandle) ReleaseTurn(turnID string) {
	h.mu.Lock()
	ch := h.turnReleases[turnID]
	h.mu.Unlock()
	if ch != nil {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
}

func (h *faultSessionHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	h.mu.Lock()
	emitStart := h.emitTurnStartedOnStart
	emitDelta := h.emitDeltaOnStart
	hold := h.holdTurn
	turnCtx, turnCancel := context.WithCancel(h.sessCtx)
	releaseCh := make(chan struct{})
	h.turnCancels[req.TurnID] = turnCancel
	h.turnReleases[req.TurnID] = releaseCh
	h.mu.Unlock()

	if emitStart {
		_ = h.cfg.Sink.Emit(ctx, protocol.EventTurnStarted, req.TurnID, protocol.TurnStartedPayload{
			TurnID: req.TurnID,
			Prompt: req.Prompt,
		})
	}

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		if emitDelta {
			_ = h.cfg.Sink.Emit(turnCtx, protocol.EventMessageDelta, req.TurnID, protocol.MessageDeltaPayload{
				MessageID: "msg_" + req.TurnID,
				Role:      protocol.RoleAssistant,
				Delta:     "working...",
			})
		}
		if hold {
			select {
			case <-turnCtx.Done():
				return
			case <-releaseCh:
			}
		} else if turnCtx.Err() != nil {
			return
		}
		_ = h.cfg.Sink.Emit(turnCtx, protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   "done: " + req.Prompt,
		})
		_ = h.cfg.Sink.Emit(turnCtx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
		})
	}()
	return nil
}

func (h *faultSessionHandle) SteerTurn(ctx context.Context, req adapter.SteerRequest) error {
	h.steerCalls.Add(1)
	h.mu.Lock()
	emitSteer := h.emitTurnSteeredOnSteer
	h.mu.Unlock()
	if emitSteer {
		_ = h.cfg.Sink.Emit(ctx, protocol.EventTurnSteered, req.TurnID, protocol.TurnSteeredPayload{
			TurnID:      req.TurnID,
			Instruction: req.Instruction,
			Annotations: req.Annotations,
		})
	}
	return nil
}

func (h *faultSessionHandle) CancelTurn(_ context.Context, turnID string) error {
	h.cancelCalls.Add(1)
	h.mu.Lock()
	err := h.cancelErr
	cancelFn := h.turnCancels[turnID]
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if cancelFn != nil {
		cancelFn()
	}
	return nil
}

func (h *faultSessionHandle) SetModel(context.Context, string) error                   { return nil }
func (h *faultSessionHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }

func (h *faultSessionHandle) Close() error {
	h.closeCount.Add(1)
	h.sessCancel()
	h.wg.Wait()
	return nil
}

func newTestOrchestratorWithStore(t *testing.T, st *store.Store, drv adapter.Driver) (*daemon.Orchestrator, *daemon.ApprovalQueue, *daemon.EventHub, protocol.Project) {
	t.Helper()
	ctx := context.Background()
	hub := daemon.NewEventHub(64)
	approvals := daemon.NewApprovalQueue(st, hub)
	orch := daemon.NewOrchestrator(daemon.OrchestratorConfig{
		HostID:    "local",
		Store:     st,
		Hub:       hub,
		Approvals: approvals,
		Drivers:   []adapter.Driver{drv},
	})
	t.Cleanup(func() {
		approvals.Close()
		_ = orch.Close()
	})

	proj := protocol.Project{
		ID:       "proj_rollback",
		HostID:   "local",
		Name:     "skein",
		RootPath: t.TempDir(),
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	return orch, approvals, hub, proj
}

func TestOrchestratorCreateSessionRollbackOnStartAndLogFailures(t *testing.T) {
	ctx := context.Background()
	st, faultDB := openFileTestStoreWithFaultDB(t)
	drv := newFaultDriver(protocol.HarnessCodex)
	orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

	// 1. StartSession fails after CreateSession row insertion -> session row cleaned up and o.live empty.
	drv.SetStartError(errors.New("harness spawn failed"))
	if _, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "fail-start",
		Harness:   protocol.HarnessCodex,
	}); err == nil {
		t.Fatal("expected CreateSession to fail when StartSession errors")
	}
	attemptedStartErrID := drv.LastAttemptedID()
	if attemptedStartErrID == "" {
		t.Fatal("expected driver to receive generated session ID")
	}
	if orch.LiveSessionCountForTest() != 0 {
		t.Fatalf("expected o.live empty after StartSession failure, got %d", orch.LiveSessionCountForTest())
	}
	_, err := st.GetSession(ctx, attemptedStartErrID)
	assertRPCErrorCode(t, err, protocol.ErrSessionNotFound)

	// 2. UpdateSession fails after StartSession succeeds -> handle closed, o.live empty, session row deleted.
	drv.SetStartError(nil)
	execSQL(t, faultDB, `CREATE TRIGGER fail_session_update BEFORE UPDATE ON sessions
BEGIN
	SELECT RAISE(ABORT, 'injected update failure');
END;`)
	if _, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "fail-update",
		Harness:   protocol.HarnessCodex,
	}); err == nil {
		t.Fatal("expected CreateSession to fail when UpdateSession errors")
	}
	dropTrigger(t, faultDB, "fail_session_update")

	handles := drv.Handles()
	if len(handles) != 1 || handles[0].closeCount.Load() != 1 {
		t.Fatalf("expected failed UpdateSession handle to be closed once, handles=%d", len(handles))
	}
	if orch.LiveSessionCountForTest() != 0 {
		t.Fatalf("expected o.live empty after UpdateSession failure, got %d", orch.LiveSessionCountForTest())
	}
	_, err = st.GetSession(ctx, handles[0].cfg.SessionID)
	assertRPCErrorCode(t, err, protocol.ErrSessionNotFound)

	// 3. EventSessionCreated insert fails -> handle closed, o.live empty, session row & resume_token deleted.
	installEventInsertFailTrigger(t, faultDB, "fail_session_created", protocol.EventSessionCreated)
	if _, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "fail-event-created",
		Harness:   protocol.HarnessCodex,
	}); err == nil {
		t.Fatal("expected CreateSession to fail when EventSessionCreated insert fails")
	}
	dropTrigger(t, faultDB, "fail_session_created")

	handles = drv.Handles()
	if len(handles) != 2 || handles[1].closeCount.Load() != 1 {
		t.Fatalf("expected failed EventSessionCreated handle to be closed once, closeCount=%d", handles[1].closeCount.Load())
	}
	if orch.LiveSessionCountForTest() != 0 {
		t.Fatalf("expected o.live empty after EventSessionCreated failure, got %d", orch.LiveSessionCountForTest())
	}
	_, err = st.GetSession(ctx, handles[1].cfg.SessionID)
	assertRPCErrorCode(t, err, protocol.ErrSessionNotFound)
	mems, memErr := st.ListMemories(ctx, proj.ID, "session")
	if memErr != nil || len(mems) != 0 {
		t.Fatalf("expected session memories cleaned up on rollback, got %+v (err=%v)", mems, memErr)
	}

	// 4. Recovery after dropping trigger succeeds cleanly and failed handles are never re-closed by orch.Close.
	sess, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "recovered-session",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession after trigger drop: %v", err)
	}
	if orch.LiveSessionCountForTest() != 1 {
		t.Fatalf("expected 1 live session after recovery, got %d", orch.LiveSessionCountForTest())
	}
	if _, err := st.GetSession(ctx, sess.ID); err != nil {
		t.Fatalf("GetSession after recovery: %v", err)
	}
	if err := orch.Close(); err != nil {
		t.Fatalf("orch.Close: %v", err)
	}
	if handles[0].closeCount.Load() != 1 || handles[1].closeCount.Load() != 1 {
		t.Fatalf("failed handles were closed again during orch.Close: h0=%d h1=%d", handles[0].closeCount.Load(), handles[1].closeCount.Load())
	}
	handles = drv.Handles()
	if len(handles) != 3 || handles[2].closeCount.Load() != 1 {
		t.Fatalf("expected recovered handle closed once on orch.Close, got %d", handles[2].closeCount.Load())
	}
}

func TestOrchestratorStartTurnAndSteerTurnRollbackOnLogFailure(t *testing.T) {
	ctx := context.Background()
	st, faultDB := openFileTestStoreWithFaultDB(t)
	drv := newFaultDriver(protocol.HarnessCodex)
	orch, _, _, proj := newTestOrchestratorWithStore(t, st, drv)

	sess, err := orch.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "turn-steer-rollback",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	h1 := drv.Handles()[0]

	// 1. EventTurnStarted insert fails (CancelTurn succeeds) -> turn aborted cleanly, retry StartTurn succeeds without ERR_SESSION_BUSY.
	h1.Configure(false, false, true, true, nil)
	installEventInsertFailTrigger(t, faultDB, "fail_turn_started", protocol.EventTurnStarted)

	if _, err := orch.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "attempt-1",
	}, "cmsg-start-1"); err == nil {
		t.Fatal("expected StartTurn to fail when EventTurnStarted insert fails")
	}
	dropTrigger(t, faultDB, "fail_turn_started")

	if h1.cancelCalls.Load() != 1 {
		t.Fatalf("expected CancelTurn called once on failed EventTurnStarted, got %d", h1.cancelCalls.Load())
	}
	if h1.closeCount.Load() != 0 {
		t.Fatalf("expected handle to stay open when CancelTurn succeeds, closeCount=%d", h1.closeCount.Load())
	}
	live, hasActive, hasPendingSteer := orch.SessionStateForTest(sess.ID)
	if !live || hasActive || hasPendingSteer {
		t.Fatalf("unexpected session state after StartTurn rollback: live=%v active=%v steer=%v", live, hasActive, hasPendingSteer)
	}
	evAfterFail, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("ReplayEvents after failed StartTurn: %v", err)
	}
	for _, ev := range evAfterFail.Events {
		if ev.Type == protocol.EventTurnStarted || ev.Type == protocol.EventMessageDelta || ev.Type == protocol.EventTurnCompleted {
			t.Fatalf("unexpected leaked turn event %q after StartTurn rollback", ev.Type)
		}
	}

	// Retry StartTurn after trigger dropped must NOT hit ERR_SESSION_BUSY.
	h1.Configure(false, false, true, false, nil)
	retryTurnID, err := orch.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "attempt-2",
	}, "cmsg-start-2")
	if err != nil {
		t.Fatalf("retry StartTurn failed: %v", err)
	}
	waitForCondition(t, 3*time.Second, "retry turn completion", func() bool {
		rep, repErr := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID})
		if repErr != nil {
			return false
		}
		for _, ev := range rep.Events {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == retryTurnID {
				return true
			}
		}
		return false
	})

	// 2. EventTurnStarted insert fails when adapter emits EventTurnStarted AND CancelTurn returns error -> evicts ls & closes handle, retry respawns cleanly.
	h1.Configure(true, false, false, true, errors.New("cancel unsupported"))
	installEventInsertFailTrigger(t, faultDB, "fail_turn_started", protocol.EventTurnStarted)

	if _, err := orch.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "attempt-cancel-fail",
	}, "cmsg-start-3"); err == nil {
		t.Fatal("expected StartTurn to fail when EventTurnStarted insert fails")
	}
	dropTrigger(t, faultDB, "fail_turn_started")

	if h1.closeCount.Load() != 1 {
		t.Fatalf("expected handle closed when CancelTurn returns error, closeCount=%d", h1.closeCount.Load())
	}
	live, hasActive, hasPendingSteer = orch.SessionStateForTest(sess.ID)
	if live || hasActive || hasPendingSteer {
		t.Fatalf("expected ls evicted after CancelTurn failure, got live=%v active=%v steer=%v", live, hasActive, hasPendingSteer)
	}

	// Configure respawned handle to emit EventTurnStarted synchronously to verify no double-logging.
	drv.ConfigureNext(true, false, false, false, nil)
	respawnedTurnID, err := orch.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "attempt-after-evict",
	}, "cmsg-start-4")
	if err != nil {
		t.Fatalf("StartTurn after eviction failed: %v", err)
	}
	if len(drv.Handles()) != 2 {
		t.Fatalf("expected lazy respawn to create second handle, got %d", len(drv.Handles()))
	}
	waitForCondition(t, 3*time.Second, "respawned turn completion", func() bool {
		rep, repErr := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID})
		if repErr != nil {
			return false
		}
		for _, ev := range rep.Events {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == respawnedTurnID {
				return true
			}
		}
		return false
	})
	repAll, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	startedCount := 0
	for _, ev := range repAll.Events {
		if ev.Type == protocol.EventTurnStarted && ev.TurnID == respawnedTurnID {
			startedCount++
			var p map[string]any
			_ = json.Unmarshal(ev.Payload, &p)
			if p["client_msg_id"] != "cmsg-start-4" {
				t.Fatalf("expected client_msg_id=cmsg-start-4, got %+v", p)
			}
		}
	}
	if startedCount != 1 {
		t.Fatalf("expected exactly 1 EventTurnStarted for %q, got %d", respawnedTurnID, startedCount)
	}

	// 3. EventTurnSteered insert fails -> aborts affected turn cleanly and cleans up pendingSteer.
	h2 := drv.Handles()[1]
	h2.Configure(false, true, false, true, nil)

	activeTurnID, err := orch.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "steerable-turn",
	}, "cmsg-steer-host")
	if err != nil {
		t.Fatalf("StartTurn for steer test: %v", err)
	}

	installEventInsertFailTrigger(t, faultDB, "fail_turn_steered", protocol.EventTurnSteered)
	if _, err := orch.SteerTurn(ctx, protocol.SteerTurnParams{
		SessionID:   sess.ID,
		TurnID:      activeTurnID,
		Instruction: "pivot now",
	}, "cmsg-steer-fail"); err == nil {
		t.Fatal("expected SteerTurn to fail when EventTurnSteered insert fails")
	}
	dropTrigger(t, faultDB, "fail_turn_steered")

	if h2.cancelCalls.Load() != 1 {
		t.Fatalf("expected affected turn to be cancelled when EventTurnSteered insert fails, cancelCalls=%d", h2.cancelCalls.Load())
	}
	live, hasActive, hasPendingSteer = orch.SessionStateForTest(sess.ID)
	if !live || hasActive || hasPendingSteer {
		t.Fatalf("expected activeTurn and pendingSteer cleared after SteerTurn rollback, got live=%v active=%v steer=%v", live, hasActive, hasPendingSteer)
	}
	repAfterSteerFail, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("ReplayEvents after SteerTurn failure: %v", err)
	}
	for _, ev := range repAfterSteerFail.Events {
		if ev.Type == protocol.EventTurnSteered && ev.TurnID == activeTurnID {
			t.Fatalf("unexpected leaked EventTurnSteered for aborted turn %q", activeTurnID)
		}
	}

	// Verify fresh turn + SteerTurn succeeds cleanly after trigger is dropped (and no double EventTurnSteered).
	recoveredTurnID, err := orch.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "recovered-steerable-turn",
	}, "cmsg-steer-host-2")
	if err != nil {
		t.Fatalf("StartTurn after SteerTurn abort: %v", err)
	}
	steeredTurnID, err := orch.SteerTurn(ctx, protocol.SteerTurnParams{
		SessionID:   sess.ID,
		TurnID:      recoveredTurnID,
		Instruction: "proceed cleanly",
	}, "cmsg-steer-ok")
	if err != nil || steeredTurnID != recoveredTurnID {
		t.Fatalf("recovered SteerTurn failed: turn=%q err=%v", steeredTurnID, err)
	}
	live, hasActive, hasPendingSteer = orch.SessionStateForTest(sess.ID)
	if !live || !hasActive || hasPendingSteer {
		t.Fatalf("unexpected state after successful SteerTurn: live=%v active=%v steer=%v", live, hasActive, hasPendingSteer)
	}
	h2.ReleaseTurn(recoveredTurnID)
	waitForCondition(t, 3*time.Second, "recovered steered turn completion", func() bool {
		rep, repErr := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID})
		if repErr != nil {
			return false
		}
		for _, ev := range rep.Events {
			if ev.Type == protocol.EventTurnCompleted && ev.TurnID == recoveredTurnID {
				return true
			}
		}
		return false
	})

	repSteerOK, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID})
	if err != nil {
		t.Fatalf("ReplayEvents final: %v", err)
	}
	steeredCount := 0
	for _, ev := range repSteerOK.Events {
		if ev.Type == protocol.EventTurnSteered && ev.TurnID == recoveredTurnID {
			steeredCount++
			var p map[string]any
			_ = json.Unmarshal(ev.Payload, &p)
			if p["client_msg_id"] != "cmsg-steer-ok" {
				t.Fatalf("expected client_msg_id=cmsg-steer-ok, got %+v", p)
			}
		}
	}
	if steeredCount != 1 {
		t.Fatalf("expected exactly 1 EventTurnSteered for %q, got %d", recoveredTurnID, steeredCount)
	}

	// 4. EventTurnSteered insert fails AND CancelTurn returns error -> evicts ls & closes handle cleanly.
	h2.Configure(false, false, false, true, errors.New("cancel unsupported"))
	activeTurn3, err := orch.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "steer-cancel-err",
	}, "cmsg-steer-host-3")
	if err != nil {
		t.Fatalf("StartTurn before steer+cancel-error: %v", err)
	}
	installEventInsertFailTrigger(t, faultDB, "fail_turn_steered", protocol.EventTurnSteered)
	if _, err := orch.SteerTurn(ctx, protocol.SteerTurnParams{
		SessionID:   sess.ID,
		TurnID:      activeTurn3,
		Instruction: "pivot fail cancel",
	}, "cmsg-steer-cancel-err"); err == nil {
		t.Fatal("expected SteerTurn to fail on EventTurnSteered trigger")
	}
	dropTrigger(t, faultDB, "fail_turn_steered")

	if h2.closeCount.Load() != 1 {
		t.Fatalf("expected h2 closed when CancelTurn errors during SteerTurn rollback, closeCount=%d", h2.closeCount.Load())
	}
	live, hasActive, hasPendingSteer = orch.SessionStateForTest(sess.ID)
	if live || hasActive || hasPendingSteer {
		t.Fatalf("expected ls evicted and turn/steer cleared, got live=%v active=%v steer=%v", live, hasActive, hasPendingSteer)
	}
}

func waitForApprovalRequestedPersisted(t *testing.T, ctx context.Context, st *store.Store, q *daemon.ApprovalQueue, sessionID, approvalID string) {
	t.Helper()
	waitForCondition(t, 2*time.Second, approvalID+" persisted and pending", func() bool {
		foundPending := false
		for _, item := range q.ListPending(sessionID) {
			if item.ApprovalID == approvalID {
				foundPending = true
				break
			}
		}
		if !foundPending {
			return false
		}
		rep, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sessionID})
		if err != nil {
			return false
		}
		for _, ev := range rep.Events {
			if ev.Type != protocol.EventApprovalRequested {
				continue
			}
			var req protocol.ApprovalRequest
			if json.Unmarshal(ev.Payload, &req) == nil && req.ApprovalID == approvalID {
				return true
			}
		}
		return false
	})
}

func TestApprovalResolveFailureRollsBackForRetryAndExpiry(t *testing.T) {
	ctx := context.Background()
	st, faultDB := openFileTestStoreWithFaultDB(t)

	proj := protocol.Project{
		ID:       "proj_appr_rb",
		HostID:   "local",
		Name:     "skein",
		RootPath: t.TempDir(),
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := protocol.Session{
		ID:        "sess_appr_rb",
		ProjectID: proj.ID,
		HostID:    "local",
		Title:     "Approval Rollback",
		Harness:   protocol.HarnessCodex,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	hub := daemon.NewEventHub(64)
	q := daemon.NewApprovalQueue(st, hub)
	t.Cleanup(q.Close)

	// 1. Failed Resolve rolls back so retrying Resolve succeeds and wakes RequestApproval.
	type reqResult struct {
		res protocol.ApprovalResolution
		err error
	}
	req1Ch := make(chan reqResult, 1)
	go func() {
		res, err := q.RequestApproval(ctx, protocol.ApprovalRequest{
			ApprovalID: "apr_retry",
			SessionID:  sess.ID,
			TurnID:     "turn_retry",
			ToolCallID: "tc_retry",
			Kind:       protocol.ApprovalCommand,
			Command:    "echo retry",
		})
		req1Ch <- reqResult{res: res, err: err}
	}()

	waitForApprovalRequestedPersisted(t, ctx, st, q, sess.ID, "apr_retry")

	installEventInsertFailTrigger(t, faultDB, "fail_approval_resolved", protocol.EventApprovalResolved)
	if _, err := q.Resolve(ctx, protocol.RespondApprovalParams{
		ApprovalID: "apr_retry",
		SessionID:  sess.ID,
		Decision:   protocol.DecisionApproveOnce,
	}); err == nil {
		t.Fatal("expected Resolve to fail when EventApprovalResolved insert fails")
	}
	dropTrigger(t, faultDB, "fail_approval_resolved")

	exists, resolving, resolved, expired, reqLogged, resLogged := q.ApprovalEntryStateForTest("apr_retry")
	if !exists || resolving || resolved || expired || !reqLogged || resLogged {
		t.Fatalf("unexpected entry state after failed Resolve: exists=%v resolving=%v resolved=%v expired=%v reqLogged=%v resLogged=%v",
			exists, resolving, resolved, expired, reqLogged, resLogged)
	}
	if q.WasApprovalResolvedLogged("apr_retry") {
		t.Fatal("expected WasApprovalResolvedLogged to remain false after failed Resolve")
	}
	if pending := q.ListPending(sess.ID); len(pending) != 1 || pending[0].ApprovalID != "apr_retry" {
		t.Fatalf("expected apr_retry to remain pending after failed Resolve, got %+v", pending)
	}
	select {
	case r := <-req1Ch:
		t.Fatalf("RequestApproval woke prematurely after failed Resolve: %+v", r)
	default:
	}

	retryRes, err := q.Resolve(ctx, protocol.RespondApprovalParams{
		ApprovalID: "apr_retry",
		SessionID:  sess.ID,
		Decision:   protocol.DecisionApproveOnce,
	})
	if err != nil {
		t.Fatalf("retry Resolve failed: %v", err)
	}
	if retryRes.Decision != protocol.DecisionApproveOnce {
		t.Fatalf("expected DecisionApproveOnce, got %q", retryRes.Decision)
	}

	select {
	case got := <-req1Ch:
		if got.err != nil || got.res.Decision != protocol.DecisionApproveOnce {
			t.Fatalf("RequestApproval wake mismatch: res=%+v err=%v", got.res, got.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for RequestApproval to wake on retry Resolve")
	}
	if !q.WasApprovalResolvedLogged("apr_retry") {
		t.Fatal("expected WasApprovalResolvedLogged=true after retry Resolve")
	}
	if pending := q.ListPending(sess.ID); len(pending) != 0 {
		t.Fatalf("expected no pending approvals after retry Resolve, got %+v", pending)
	}

	// 2. Failing Resolve followed by context cancellation still emits fallback DecisionDeny.
	req2Ctx, req2Cancel := context.WithCancel(ctx)
	req2Ch := make(chan error, 1)
	go func() {
		_, rErr := q.RequestApproval(req2Ctx, protocol.ApprovalRequest{
			ApprovalID: "apr_expire_ctx",
			SessionID:  sess.ID,
			TurnID:     "turn_exp_ctx",
			ToolCallID: "tc_exp_ctx",
			Kind:       protocol.ApprovalCommand,
			Command:    "echo exp_ctx",
		})
		req2Ch <- rErr
	}()

	waitForApprovalRequestedPersisted(t, ctx, st, q, sess.ID, "apr_expire_ctx")

	installEventInsertFailTrigger(t, faultDB, "fail_approval_resolved", protocol.EventApprovalResolved)
	if _, err := q.Resolve(ctx, protocol.RespondApprovalParams{
		ApprovalID: "apr_expire_ctx",
		SessionID:  sess.ID,
		Decision:   protocol.DecisionApproveSession,
	}); err == nil {
		t.Fatal("expected Resolve to fail on trigger")
	}
	dropTrigger(t, faultDB, "fail_approval_resolved")

	req2Cancel()
	select {
	case rErr := <-req2Ch:
		if !errors.Is(rErr, context.Canceled) {
			t.Fatalf("expected context.Canceled from RequestApproval, got %v", rErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for RequestApproval cancellation")
	}

	assertFallbackDenyLogged(t, st, sess.ID, "turn_exp_ctx", "apr_expire_ctx")
	_, postExpireErr := q.Resolve(ctx, protocol.RespondApprovalParams{
		ApprovalID: "apr_expire_ctx",
		SessionID:  sess.ID,
		Decision:   protocol.DecisionApproveOnce,
	})
	assertRPCErrorCode(t, postExpireErr, protocol.ErrApprovalExpired)

	// 2b. Failing Resolve followed by CancelSessionApprovals still emits fallback DecisionDeny.
	req2bCh := make(chan error, 1)
	go func() {
		_, rErr := q.RequestApproval(ctx, protocol.ApprovalRequest{
			ApprovalID: "apr_expire_cancel",
			SessionID:  sess.ID,
			TurnID:     "turn_exp_cancel",
			ToolCallID: "tc_exp_cancel",
			Kind:       protocol.ApprovalCommand,
			Command:    "echo exp_cancel",
		})
		req2bCh <- rErr
	}()

	waitForApprovalRequestedPersisted(t, ctx, st, q, sess.ID, "apr_expire_cancel")

	installEventInsertFailTrigger(t, faultDB, "fail_approval_resolved", protocol.EventApprovalResolved)
	if _, err := q.Resolve(ctx, protocol.RespondApprovalParams{
		ApprovalID: "apr_expire_cancel",
		SessionID:  sess.ID,
		Decision:   protocol.DecisionApproveOnce,
	}); err == nil {
		t.Fatal("expected Resolve to fail on trigger")
	}
	dropTrigger(t, faultDB, "fail_approval_resolved")

	q.CancelSessionApprovals(sess.ID)
	select {
	case rErr := <-req2bCh:
		assertRPCErrorCode(t, rErr, protocol.ErrApprovalExpired)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for CancelSessionApprovals wake")
	}
	assertFallbackDenyLogged(t, st, sess.ID, "turn_exp_cancel", "apr_expire_cancel")

	// 3. Concurrent expiry while Resolve is in flight and subsequently fails still emits a single fallback DecisionDeny.
	req3Ctx, req3Cancel := context.WithCancel(ctx)
	req3Ch := make(chan error, 1)
	go func() {
		_, rErr := q.RequestApproval(req3Ctx, protocol.ApprovalRequest{
			ApprovalID: "apr_expire_race",
			SessionID:  sess.ID,
			TurnID:     "turn_exp_race",
			ToolCallID: "tc_exp_race",
			Kind:       protocol.ApprovalCommand,
			Command:    "echo exp_race",
		})
		req3Ch <- rErr
	}()

	waitForApprovalRequestedPersisted(t, ctx, st, q, sess.ID, "apr_expire_race")

	execSQL(t, faultDB, `CREATE TRIGGER fail_non_deny_approval BEFORE INSERT ON session_events
WHEN NEW.event_type = 'approval.resolved'
 AND json_extract(NEW.payload_json, '$.decision') != 'deny'
BEGIN
	SELECT RAISE(ABORT, 'injected non-deny approval failure');
END;`)

	enteredCh := make(chan struct{})
	proceedCh := make(chan struct{})
	q.SetBeforeResolveAppendForTest(func() {
		close(enteredCh)
		<-proceedCh
	})

	resolveRaceCh := make(chan error, 1)
	go func() {
		_, rErr := q.Resolve(ctx, protocol.RespondApprovalParams{
			ApprovalID: "apr_expire_race",
			SessionID:  sess.ID,
			Decision:   protocol.DecisionApproveOnce,
		})
		resolveRaceCh <- rErr
	}()

	select {
	case <-enteredCh:
	case <-time.After(2 * time.Second):
		close(proceedCh)
		dropTrigger(t, faultDB, "fail_non_deny_approval")
		t.Fatal("timed out waiting for Resolve to reach AppendEvent hook")
	}

	// Concurrent Resolve while resolving==true must return ErrSessionBusy.
	_, busyErr := q.Resolve(ctx, protocol.RespondApprovalParams{
		ApprovalID: "apr_expire_race",
		SessionID:  sess.ID,
		Decision:   protocol.DecisionApproveOnce,
	})
	assertRPCErrorCode(t, busyErr, protocol.ErrSessionBusy)

	// Trigger expiry while Resolve is paused before AppendEvent; expireEntryWithCleanup defers emission.
	req3Cancel()
	select {
	case rErr := <-req3Ch:
		if !errors.Is(rErr, context.Canceled) {
			close(proceedCh)
			dropTrigger(t, faultDB, "fail_non_deny_approval")
			t.Fatalf("expected context.Canceled from RequestApproval race, got %v", rErr)
		}
	case <-time.After(3 * time.Second):
		close(proceedCh)
		dropTrigger(t, faultDB, "fail_non_deny_approval")
		t.Fatal("timed out waiting for RequestApproval race cancellation")
	}

	_, resolving, resolved, expired, _, resLogged = q.ApprovalEntryStateForTest("apr_expire_race")
	if !resolving || resolved || !expired || resLogged {
		close(proceedCh)
		dropTrigger(t, faultDB, "fail_non_deny_approval")
		t.Fatalf("expected deferred expiry state while resolving, got resolving=%v resolved=%v expired=%v resLogged=%v",
			resolving, resolved, expired, resLogged)
	}

	close(proceedCh)
	select {
	case rErr := <-resolveRaceCh:
		if rErr == nil {
			dropTrigger(t, faultDB, "fail_non_deny_approval")
			t.Fatal("expected paused Resolve to fail on trigger")
		}
	case <-time.After(3 * time.Second):
		dropTrigger(t, faultDB, "fail_non_deny_approval")
		t.Fatal("timed out waiting for paused Resolve to finish")
	}
	dropTrigger(t, faultDB, "fail_non_deny_approval")

	assertApprovalResolvedDecisionCount(t, st, sess.ID, "turn_exp_race", "apr_expire_race", protocol.DecisionDeny, 1)

	// 4. Concurrent expiry while Resolve is in flight and subsequently succeeds emits only the resolved decision (no duplicate deny).
	req4Ctx, req4Cancel := context.WithCancel(ctx)
	req4Ch := make(chan error, 1)
	go func() {
		_, rErr := q.RequestApproval(req4Ctx, protocol.ApprovalRequest{
			ApprovalID: "apr_win_race",
			SessionID:  sess.ID,
			TurnID:     "turn_win_race",
			ToolCallID: "tc_win_race",
			Kind:       protocol.ApprovalCommand,
			Command:    "echo win_race",
		})
		req4Ch <- rErr
	}()

	waitForApprovalRequestedPersisted(t, ctx, st, q, sess.ID, "apr_win_race")

	enteredWinCh := make(chan struct{})
	proceedWinCh := make(chan struct{})
	q.SetBeforeResolveAppendForTest(func() {
		close(enteredWinCh)
		<-proceedWinCh
	})

	resolveWinCh := make(chan error, 1)
	go func() {
		_, rErr := q.Resolve(ctx, protocol.RespondApprovalParams{
			ApprovalID: "apr_win_race",
			SessionID:  sess.ID,
			Decision:   protocol.DecisionApproveOnce,
		})
		resolveWinCh <- rErr
	}()

	select {
	case <-enteredWinCh:
	case <-time.After(2 * time.Second):
		close(proceedWinCh)
		t.Fatal("timed out waiting for win Resolve hook")
	}
	q.SetBeforeResolveAppendForTest(nil)

	req4Cancel()
	select {
	case rErr := <-req4Ch:
		if !errors.Is(rErr, context.Canceled) {
			close(proceedWinCh)
			t.Fatalf("expected context.Canceled from RequestApproval win race, got %v", rErr)
		}
	case <-time.After(3 * time.Second):
		close(proceedWinCh)
		t.Fatal("timed out waiting for RequestApproval win race cancellation")
	}

	close(proceedWinCh)
	select {
	case rErr := <-resolveWinCh:
		if rErr != nil {
			t.Fatalf("expected win Resolve to succeed, got %v", rErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for win Resolve to finish")
	}

	assertApprovalResolvedDecisionCount(t, st, sess.ID, "turn_win_race", "apr_win_race", protocol.DecisionApproveOnce, 1)
}

func assertFallbackDenyLogged(t *testing.T, st *store.Store, sessionID, turnID, approvalID string) {
	t.Helper()
	assertApprovalResolvedDecisionCount(t, st, sessionID, turnID, approvalID, protocol.DecisionDeny, 1)
}

func assertApprovalResolvedDecisionCount(
	t *testing.T,
	st *store.Store,
	sessionID string,
	turnID string,
	approvalID string,
	wantDecision protocol.ApprovalDecision,
	wantCount int,
) {
	t.Helper()
	rep, err := st.ReplayEvents(context.Background(), protocol.ReplayEventsParams{
		SessionID: sessionID,
		Limit:     100,
	})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	count := 0
	for _, ev := range rep.Events {
		if ev.Type != protocol.EventApprovalResolved || ev.TurnID != turnID {
			continue
		}
		var res protocol.ApprovalResolution
		if err := json.Unmarshal(ev.Payload, &res); err != nil {
			t.Fatalf("unmarshal EventApprovalResolved: %v", err)
		}
		if res.ApprovalID != approvalID {
			continue
		}
		count++
		if res.Decision != wantDecision {
			t.Fatalf("expected %q for %q, got %q", wantDecision, approvalID, res.Decision)
		}
	}
	if count != wantCount {
		t.Fatalf("expected exactly %d %q event(s) for %q (turn=%q), got %d", wantCount, wantDecision, approvalID, turnID, count)
	}
}

// -----------------------------------------------------------------------------
// Slice A Tests: SourceContext, Boundary Approvals, Turn Queue, Handoff, Plan
// -----------------------------------------------------------------------------

type controlledDriver struct {
	kind     protocol.HarnessKind
	canSteer bool
	blocking bool

	mu      sync.Mutex
	handles []*controlledHandle
}

func (d *controlledDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *controlledDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "Controlled " + string(d.kind),
		Available:   true,
		Capabilities: protocol.Capabilities{
			CanSteer:            d.canSteer,
			CanFork:             true,
			CanResume:           true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

func (d *controlledDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	sessCtx, cancel := context.WithCancel(context.Background())
	h := &controlledHandle{
		kind:          d.kind,
		cfg:           cfg,
		canSteer:      d.canSteer,
		blocking:      d.blocking,
		sessCtx:       sessCtx,
		cancel:        cancel,
		turnStartedCh: make(chan string, 16),
		releaseCh:     make(chan string, 16),
		steeredCh:     make(chan string, 16),
	}
	d.mu.Lock()
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *controlledDriver) HandleForSession(sessionID string) *controlledHandle {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, h := range d.handles {
		if h.cfg.SessionID == sessionID {
			return h
		}
	}
	return nil
}

type controlledHandle struct {
	kind     protocol.HarnessKind
	cfg      adapter.SessionConfig
	canSteer bool
	blocking bool

	mu      sync.Mutex
	prompts []string
	steers  []string

	turnStartedCh chan string
	releaseCh     chan string
	steeredCh     chan string

	sessCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func (h *controlledHandle) Kind() protocol.HarnessKind { return h.kind }
func (h *controlledHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            h.canSteer,
		CanFork:             true,
		CanResume:           true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func (h *controlledHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	h.mu.Lock()
	h.prompts = append(h.prompts, req.Prompt)
	h.mu.Unlock()

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		select {
		case h.turnStartedCh <- req.Prompt:
		default:
		}
		stopReason := "end_turn"
		if h.blocking {
			select {
			case reason := <-h.releaseCh:
				if reason != "" {
					stopReason = reason
				}
			case <-h.sessCtx.Done():
				stopReason = "cancelled"
			}
		}
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   "handled: " + req.Prompt,
		})
		_ = h.cfg.Sink.Emit(h.sessCtx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: stopReason,
		})
	}()
	return nil
}

func (h *controlledHandle) SteerTurn(_ context.Context, req adapter.SteerRequest) error {
	h.mu.Lock()
	h.steers = append(h.steers, req.Instruction)
	h.mu.Unlock()
	select {
	case h.steeredCh <- req.Instruction:
	default:
	}
	return nil
}

func (h *controlledHandle) CancelTurn(_ context.Context, _ string) error          { return nil }
func (h *controlledHandle) SetModel(_ context.Context, _ string) error            { return nil }
func (h *controlledHandle) SetAccessMode(_ context.Context, _ protocol.AccessMode) error { return nil }
func (h *controlledHandle) Close() error {
	h.cancel()
	h.wg.Wait()
	return nil
}

func (h *controlledHandle) Prompts() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.prompts)
}

func TestDaemonSourceContextDecoupledFromLiveCheckout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)
	mainHead := runGitCmd(t, repo, "rev-parse", "HEAD")

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Main Branch Conversation",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	if sess.SourceContext == nil {
		t.Fatalf("expected SourceContext captured on session.create")
	}
	if sess.SourceContext.Branch != "main" || sess.SourceContext.HeadSHA != mainHead || sess.SourceContext.CapturedAt.IsZero() {
		t.Fatalf("unexpected initial SourceContext: %+v (want branch=main head=%s)", sess.SourceContext, mainHead)
	}

	// Switch branch in the live checkout and commit on the new branch, then refresh worktrees.
	runGitCmd(t, repo, "checkout", "-b", "feat/switched-checkout")
	if err := os.WriteFile(filepath.Join(repo, "switched.txt"), []byte("new branch\n"), 0o644); err != nil {
		t.Fatalf("write switched.txt: %v", err)
	}
	runGitCmd(t, repo, "add", "switched.txt")
	runGitCmd(t, repo, "commit", "-m", "feat: switched checkout commit")

	var wts []protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeList, daemon.ProjectIDParams{ProjectID: openRes.ID}, &wts); err != nil {
		t.Fatalf("worktree.list: %v", err)
	}
	if len(wts) == 0 || wts[0].Branch != "feat/switched-checkout" {
		t.Fatalf("expected live worktree to reflect switched branch, got %+v", wts)
	}

	// Historical session SourceContext MUST still show the original branch & head SHA.
	var reloaded protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionGet, daemon.SessionIDParams{SessionID: sess.ID}, &reloaded); err != nil {
		t.Fatalf("session.get: %v", err)
	}
	if reloaded.SourceContext == nil ||
		reloaded.SourceContext.Branch != "main" ||
		reloaded.SourceContext.HeadSHA != mainHead {
		t.Fatalf("expected historical SourceContext unchanged after branch switch, got %+v", reloaded.SourceContext)
	}
}

func TestDaemonBoundaryApprovalAutoApproveAndInboxEscalation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sessAsk protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		Title:      "Boundary Test Ask",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	}, &sessAsk); err != nil {
		t.Fatalf("session.create ask: %v", err)
	}

	q := srv.Orchestrator().Approvals()

	// 1. Default policy (AutoApproveWorkspaceWrites=false) + AccessAsk: workspace write blocks & escalates to inbox.
	askDone := make(chan protocol.ApprovalResolution, 1)
	go func() {
		res, err := q.RequestApproval(ctx, protocol.ApprovalRequest{
			ApprovalID: "apr_ws_ask",
			SessionID:  sessAsk.ID,
			TurnID:     "turn_b1",
			Kind:       protocol.ApprovalFileEdit,
			FilePath:   filepath.Join(repo, "README.md"),
		})
		if err == nil {
			askDone <- res
		}
	}()

	waitForApprovalRequestedPersisted(t, ctx, srv.Store(), q, sessAsk.ID, "apr_ws_ask")
	var pending []protocol.ApprovalRequest
	if err := cli.Call(ctx, protocol.MethodApprovalList, daemon.ApprovalListParams{SessionID: sessAsk.ID}, &pending); err != nil {
		t.Fatalf("approval.list: %v", err)
	}
	if len(pending) != 1 || pending[0].Boundary != protocol.BoundaryWorkspaceWrite || pending[0].AutoApproved {
		t.Fatalf("expected pending BoundaryWorkspaceWrite approval, got %+v", pending)
	}
	if err := cli.Call(ctx, protocol.MethodApprovalRespond, protocol.RespondApprovalParams{
		ApprovalID: "apr_ws_ask",
		SessionID:  sessAsk.ID,
		Decision:   protocol.DecisionApproveOnce,
	}, nil); err != nil {
		t.Fatalf("approval.respond: %v", err)
	}
	select {
	case res := <-askDone:
		if res.Decision != protocol.DecisionApproveOnce {
			t.Fatalf("unexpected ask resolution: %+v", res)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for manual approval")
	}

	// 2. Enable AutoApproveWorkspaceWrites policy -> workspace write auto-approves immediately with audit trail.
	q.SetBoundaryPolicy(daemon.ApprovalBoundaryPolicy{AutoApproveWorkspaceWrites: true})
	autoRes, err := q.RequestApproval(ctx, protocol.ApprovalRequest{
		ApprovalID: "apr_ws_auto",
		SessionID:  sessAsk.ID,
		TurnID:     "turn_b2",
		Kind:       protocol.ApprovalFileEdit,
		FilePath:   filepath.Join(repo, "README.md"),
	})
	if err != nil {
		t.Fatalf("RequestApproval auto workspace write: %v", err)
	}
	if autoRes.Decision != protocol.DecisionApproveOnce || autoRes.Note != "auto_approved:workspace_write" {
		t.Fatalf("unexpected auto-approve resolution: %+v", autoRes)
	}
	if gotPending := q.ListPending(sessAsk.ID); len(gotPending) != 0 {
		t.Fatalf("expected 0 pending approvals after auto-approve, got %+v", gotPending)
	}

	// Verify audit trail persisted EventApprovalRequested(AutoApproved=true) + EventApprovalResolved.
	rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sessAsk.ID, Limit: 100})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	var sawAutoReq, sawAutoRes bool
	for _, ev := range rep.Events {
		if ev.TurnID != "turn_b2" {
			continue
		}
		if ev.Type == protocol.EventApprovalRequested {
			var r protocol.ApprovalRequest
			if json.Unmarshal(ev.Payload, &r) == nil && r.ApprovalID == "apr_ws_auto" && r.Boundary == protocol.BoundaryWorkspaceWrite && r.AutoApproved {
				sawAutoReq = true
			}
		}
		if ev.Type == protocol.EventApprovalResolved {
			var r protocol.ApprovalResolution
			if json.Unmarshal(ev.Payload, &r) == nil && r.ApprovalID == "apr_ws_auto" && r.Decision == protocol.DecisionApproveOnce && r.Note == "auto_approved:workspace_write" {
				sawAutoRes = true
			}
		}
	}
	if !sawAutoReq || !sawAutoRes {
		t.Fatalf("missing auto-approve audit trail: req=%v res=%v", sawAutoReq, sawAutoRes)
	}

	// 3. Even with AccessFullAuto + AutoApproveWorkspaceWrites=true, secrets / outside_workspace / network / destructive_git MUST escalate to Inbox!
	if err := cli.Call(ctx, protocol.MethodSessionSetAccessMode, daemon.SessionSetAccessModeParams{
		SessionID:  sessAsk.ID,
		AccessMode: protocol.AccessFullAuto,
	}, nil); err != nil {
		t.Fatalf("session.set_access_mode full_auto: %v", err)
	}

	escalatingCases := []struct {
		id       string
		req      protocol.ApprovalRequest
		wantBnd  protocol.ApprovalBoundary
	}{
		{
			id: "apr_esc_secret",
			req: protocol.ApprovalRequest{
				ApprovalID: "apr_esc_secret",
				SessionID:  sessAsk.ID,
				TurnID:     "turn_b3",
				Kind:       protocol.ApprovalFileEdit,
				FilePath:   filepath.Join(repo, ".env"),
			},
			wantBnd: protocol.BoundarySecrets,
		},
		{
			id: "apr_esc_outside",
			req: protocol.ApprovalRequest{
				ApprovalID: "apr_esc_outside",
				SessionID:  sessAsk.ID,
				TurnID:     "turn_b3",
				Kind:       protocol.ApprovalFileEdit,
				FilePath:   filepath.Join(filepath.Dir(repo), "outside-file.txt"),
			},
			wantBnd: protocol.BoundaryOutsideWorkspace,
		},
		{
			id: "apr_esc_network",
			req: protocol.ApprovalRequest{
				ApprovalID: "apr_esc_network",
				SessionID:  sessAsk.ID,
				TurnID:     "turn_b3",
				Kind:       protocol.ApprovalCommand,
				Command:    "curl -s https://example.com",
				Cwd:        repo,
			},
			wantBnd: protocol.BoundaryNetwork,
		},
		{
			id: "apr_esc_git",
			req: protocol.ApprovalRequest{
				ApprovalID: "apr_esc_git",
				SessionID:  sessAsk.ID,
				TurnID:     "turn_b3",
				Kind:       protocol.ApprovalCommand,
				Command:    "git push --force origin main",
				Cwd:        repo,
			},
			wantBnd: protocol.BoundaryDestructiveGit,
		},
		{
			id: "apr_esc_multipath_outside",
			req: protocol.ApprovalRequest{
				ApprovalID: "apr_esc_multipath_outside",
				SessionID:  sessAsk.ID,
				TurnID:     "turn_b3",
				Kind:       protocol.ApprovalFileEdit,
				FilePath:   filepath.Join(repo, "README.md"),
				FilePaths: []string{
					filepath.Join(repo, "README.md"),
					filepath.Join(filepath.Dir(repo), "escape-second.txt"),
				},
				Cwd: repo,
			},
			wantBnd: protocol.BoundaryOutsideWorkspace,
		},
		{
			id: "apr_esc_multipath_secret",
			req: protocol.ApprovalRequest{
				ApprovalID: "apr_esc_multipath_secret",
				SessionID:  sessAsk.ID,
				TurnID:     "turn_b3",
				Kind:       protocol.ApprovalFileEdit,
				FilePath:   filepath.Join(repo, "README.md"),
				FilePaths: []string{
					filepath.Join(repo, "README.md"),
					filepath.Join(repo, ".env"),
				},
				Cwd: repo,
			},
			wantBnd: protocol.BoundarySecrets,
		},
		{
			id: "apr_esc_spoofed_boundary",
			req: protocol.ApprovalRequest{
				ApprovalID: "apr_esc_spoofed_boundary",
				SessionID:  sessAsk.ID,
				TurnID:     "turn_b3",
				Kind:       protocol.ApprovalFileEdit,
				Boundary:   protocol.BoundaryWorkspaceWrite,
				FilePath:   filepath.Join(repo, "README.md"),
				FilePaths: []string{
					filepath.Join(repo, "README.md"),
					filepath.Join(filepath.Dir(repo), "spoofed-outside.txt"),
				},
				Cwd: repo,
			},
			wantBnd: protocol.BoundaryOutsideWorkspace,
		},
		{
			id: "apr_esc_empty_edit_paths",
			req: protocol.ApprovalRequest{
				ApprovalID: "apr_esc_empty_edit_paths",
				SessionID:  sessAsk.ID,
				TurnID:     "turn_b3",
				Kind:       protocol.ApprovalFileEdit,
				Cwd:        repo,
			},
			wantBnd: protocol.BoundaryCommand,
		},
	}

	for _, ec := range escalatingCases {
		doneCh := make(chan protocol.ApprovalResolution, 1)
		go func(r protocol.ApprovalRequest) {
			res, rErr := q.RequestApproval(ctx, r)
			if rErr == nil {
				doneCh <- res
			}
		}(ec.req)

		waitForApprovalRequestedPersisted(t, ctx, srv.Store(), q, sessAsk.ID, ec.id)
		list := q.ListPending(sessAsk.ID)
		if len(list) != 1 || list[0].ApprovalID != ec.id || list[0].Boundary != ec.wantBnd || list[0].AutoApproved {
			t.Fatalf("expected %s to escalate as %q, got %+v", ec.id, ec.wantBnd, list)
		}
		if _, err := q.Resolve(ctx, protocol.RespondApprovalParams{
			ApprovalID: ec.id,
			SessionID:  sessAsk.ID,
			Decision:   protocol.DecisionDeny,
		}); err != nil {
			t.Fatalf("Resolve %s: %v", ec.id, err)
		}
		select {
		case res := <-doneCh:
			if res.Decision != protocol.DecisionDeny {
				t.Fatalf("expected DecisionDeny for %s, got %+v", ec.id, res)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for escalated approval %s", ec.id)
		}
	}

	// 4. With default policy (AutoApproveWorkspaceWrites=false), AccessAutoEdit also auto-approves
	//    all-inside multi-path workspace writes using strictly DecisionApproveOnce.
	q.SetBoundaryPolicy(daemon.ApprovalBoundaryPolicy{AutoApproveWorkspaceWrites: false})
	if err := cli.Call(ctx, protocol.MethodSessionSetAccessMode, daemon.SessionSetAccessModeParams{
		SessionID:  sessAsk.ID,
		AccessMode: protocol.AccessAutoEdit,
	}, nil); err != nil {
		t.Fatalf("session.set_access_mode auto_edit: %v", err)
	}
	autoEditRes, err := q.RequestApproval(ctx, protocol.ApprovalRequest{
		ApprovalID: "apr_ws_auto_edit_mode",
		SessionID:  sessAsk.ID,
		TurnID:     "turn_b4",
		Kind:       protocol.ApprovalFileEdit,
		FilePath:   filepath.Join(repo, "README.md"),
		FilePaths: []string{
			filepath.Join(repo, "README.md"),
			filepath.Join(repo, "pkg", "ok.go"),
		},
	})
	if err != nil || autoEditRes.Decision != protocol.DecisionApproveOnce {
		t.Fatalf("expected AccessAutoEdit to auto-approve workspace write with DecisionApproveOnce, got res=%+v err=%v", autoEditRes, err)
	}
}

func TestDaemonTurnQueueAutoDrainAndDequeue(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := &controlledDriver{kind: protocol.HarnessCodex, canSteer: true, blocking: true}
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Queue Test",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sess.ID},
	}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	h := drv.HandleForSession(sess.ID)
	if h == nil {
		t.Fatal("expected controlledHandle for session")
	}

	// 1. QueueTurn on idle session starts immediately with Position == 0.
	var qIdle protocol.QueueTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
		SessionID: sess.ID,
		Prompt:    "turn-1",
	}, &qIdle); err != nil {
		t.Fatalf("turn.queue idle: %v", err)
	}
	if qIdle.Position != 0 {
		t.Fatalf("expected Position=0 on idle QueueTurn, got %+v", qIdle)
	}
	select {
	case p := <-h.turnStartedCh:
		if p != "turn-1" {
			t.Fatalf("expected turn-1 started, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn-1 to start")
	}

	// 2. While turn-1 is running, enqueue q1, q2, q3.
	var q1, q2, q3 protocol.QueueTurnResult
	for i, tc := range []struct {
		prompt string
		out    *protocol.QueueTurnResult
	}{
		{"queued-1", &q1},
		{"queued-2-remove", &q2},
		{"queued-3", &q3},
	} {
		if err := cli.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
			SessionID: sess.ID,
			Prompt:    tc.prompt,
		}, tc.out); err != nil {
			t.Fatalf("turn.queue[%d]: %v", i, err)
		}
		if tc.out.Position != i+1 || tc.out.QueueID == "" {
			t.Fatalf("unexpected QueueTurnResult[%d]: %+v", i, tc.out)
		}
	}

	// 3. Dequeue q2 before turn-1 finishes.
	if err := cli.Call(ctx, protocol.MethodTurnDequeue, protocol.DequeueTurnParams{
		SessionID: sess.ID,
		QueueID:   q2.QueueID,
	}, nil); err != nil {
		t.Fatalf("turn.dequeue q2: %v", err)
	}
	cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		if env.Type != protocol.EventTurnQueued {
			return false
		}
		var p protocol.TurnQueuedPayload
		return json.Unmarshal(env.Payload, &p) == nil && p.QueueID == q2.QueueID && p.Action == "dequeued"
	})

	// 4. Complete turn-1 -> q1 auto-dispatches.
	h.releaseCh <- "end_turn"
	select {
	case p := <-h.turnStartedCh:
		if p != "queued-1" {
			t.Fatalf("expected queued-1 auto-dispatched next, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for queued-1 auto-dispatch")
	}

	// 5. Complete q1 -> q3 auto-dispatches (skipping dequeued q2).
	h.releaseCh <- "end_turn"
	select {
	case p := <-h.turnStartedCh:
		if p != "queued-3" {
			t.Fatalf("expected queued-3 auto-dispatched next, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for queued-3 auto-dispatch")
	}

	// 6. Enqueue q4 while q3 is active, then finish q3 with stop_reason="cancelled" -> q4 must NOT auto-drain!
	var q4 protocol.QueueTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
		SessionID: sess.ID,
		Prompt:    "queued-4-after-cancel",
	}, &q4); err != nil {
		t.Fatalf("turn.queue q4: %v", err)
	}
	h.releaseCh <- "cancelled"
	cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		if env.Type != protocol.EventTurnCompleted {
			return false
		}
		var p protocol.TurnCompletedPayload
		return json.Unmarshal(env.Payload, &p) == nil && p.StopReason == "cancelled"
	})

	select {
	case unexpected := <-h.turnStartedCh:
		t.Fatalf("expected cancelled turn NOT to auto-drain queue, but %q started", unexpected)
	case <-time.After(150 * time.Millisecond):
	}

	gotPrompts := h.Prompts()
	wantPrompts := []string{"turn-1", "queued-1", "queued-3"}
	if !slices.Equal(gotPrompts, wantPrompts) {
		t.Fatalf("executed prompt order = %v, want %v", gotPrompts, wantPrompts)
	}
}

func TestDaemonHandoffSessionAndUpdatePlan(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drvSteer := &controlledDriver{kind: protocol.HarnessCodex, canSteer: true, blocking: false}
	drvSteerBusy := &controlledDriver{kind: protocol.HarnessOMP, canSteer: true, blocking: true}
	drvNoSteer := &controlledDriver{kind: protocol.HarnessOpenCode, canSteer: false, blocking: true}
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drvSteer, drvSteerBusy, drvNoSteer},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// 1. Create parent session and run goal-directed handoff with edited summary prompt.
	var parent protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		Title:      "Parent Investigation",
		Harness:    protocol.HarnessCodex,
		Model:      "gpt-5-codex",
		AccessMode: protocol.AccessAutoEdit,
	}, &parent); err != nil {
		t.Fatalf("session.create parent: %v", err)
	}

	var handoffRes protocol.SessionHandoffResult
	if err := cli.Call(ctx, protocol.MethodSessionHandoff, protocol.SessionHandoffParams{
		SessionID:     parent.ID,
		Goal:          "Implement SQLite v2 migration",
		SummaryPrompt: "Carry forward only schema v2 decisions and write tests.",
	}, &handoffRes); err != nil {
		t.Fatalf("session.handoff: %v", err)
	}
	child := handoffRes.Session
	if child.ID == "" || child.ParentSessionID != parent.ID ||
		child.Title != "Implement SQLite v2 migration" ||
		child.ProjectID != parent.ProjectID ||
		child.WorktreeID != parent.WorktreeID ||
		child.Model != parent.Model ||
		child.AccessMode != parent.AccessMode ||
		child.SourceContext == nil ||
		handoffRes.TurnID == "" {
		t.Fatalf("unexpected handoff result: %+v", handoffRes)
	}

	childHandle := drvSteer.HandleForSession(child.ID)
	if childHandle == nil {
		t.Fatal("expected child handle for handoff session")
	}
	select {
	case p := <-childHandle.turnStartedCh:
		if p != "Carry forward only schema v2 decisions and write tests." {
			t.Fatalf("unexpected handoff summary prompt executed: %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for handoff initial turn")
	}

	// Wait for child's initial turn to complete so we can test idle plan.update.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, active, _ := srv.Orchestrator().SessionStateForTest(child.ID)
		if !active {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 2. UpdatePlan with SendToAgent=false persists EventPlanUpdated without starting a turn.
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{child.ID},
	}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodPlanUpdate, protocol.UpdatePlanParams{
		SessionID: child.ID,
		Steps: []protocol.PlanStep{
			{Title: "Add schema migration", Status: "done"},
			{Title: "Write unit tests", Status: "in_progress"},
		},
		SendToAgent: false,
	}, nil); err != nil {
		t.Fatalf("plan.update (no send): %v", err)
	}
	planEv := cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		return env.Type == protocol.EventPlanUpdated && env.SessionID == child.ID
	})
	var planPayload protocol.PlanUpdatedPayload
	if err := json.Unmarshal(planEv.Payload, &planPayload); err != nil {
		t.Fatalf("unmarshal EventPlanUpdated: %v", err)
	}
	if len(planPayload.Steps) != 2 || planPayload.Steps[0].ID != "step_1" || planPayload.Steps[1].Status != "in_progress" {
		t.Fatalf("unexpected persisted plan payload: %+v", planPayload)
	}

	// 3. UpdatePlan with SendToAgent=true on idle session starts a turn with the revised plan.
	if err := cli.Call(ctx, protocol.MethodPlanUpdate, protocol.UpdatePlanParams{
		SessionID: child.ID,
		Steps: []protocol.PlanStep{
			{ID: "s1", Title: "Add schema migration", Status: "done"},
			{ID: "s2", Title: "Verify race detector", Status: "pending"},
		},
		SendToAgent: true,
		Note:        "Prioritize race safety",
	}, nil); err != nil {
		t.Fatalf("plan.update (send idle): %v", err)
	}
	select {
	case p := <-childHandle.turnStartedCh:
		if !strings.Contains(p, "Verify race detector") || !strings.Contains(p, "Prioritize race safety") {
			t.Fatalf("unexpected plan revision prompt: %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for plan.update turn on idle session")
	}

	// 4. UpdatePlan with SendToAgent=true on running steerable session steers the active turn.
	var steerBusySess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Steerable Busy Plan Session",
		Harness:   protocol.HarnessOMP,
	}, &steerBusySess); err != nil {
		t.Fatalf("session.create omp: %v", err)
	}
	steerBusyHandle := drvSteerBusy.HandleForSession(steerBusySess.ID)
	if err := cli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: steerBusySess.ID,
		Prompt:    "initial steerable turn",
	}, nil); err != nil {
		t.Fatalf("turn.start steerable busy: %v", err)
	}
	<-steerBusyHandle.turnStartedCh

	if err := cli.Call(ctx, protocol.MethodPlanUpdate, protocol.UpdatePlanParams{
		SessionID: steerBusySess.ID,
		Steps: []protocol.PlanStep{
			{Title: "Steered plan revision step", Status: "in_progress"},
		},
		SendToAgent: true,
		Note:        "Adjust mid-turn",
	}, nil); err != nil {
		t.Fatalf("plan.update (send busy steerable): %v", err)
	}
	select {
	case inst := <-steerBusyHandle.steeredCh:
		if !strings.Contains(inst, "Steered plan revision step") || !strings.Contains(inst, "Adjust mid-turn") {
			t.Fatalf("unexpected steered plan instruction: %q", inst)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for plan.update to steer active turn")
	}
	steerBusyHandle.releaseCh <- "end_turn"

	// 5. UpdatePlan with SendToAgent=true on running non-steerable session queues the revision prompt.
	var noSteerSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Non-Steerable Plan Session",
		Harness:   protocol.HarnessOpenCode,
	}, &noSteerSess); err != nil {
		t.Fatalf("session.create opencode: %v", err)
	}
	noSteerHandle := drvNoSteer.HandleForSession(noSteerSess.ID)
	if err := cli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: noSteerSess.ID,
		Prompt:    "initial busy turn",
	}, nil); err != nil {
		t.Fatalf("turn.start busy: %v", err)
	}
	<-noSteerHandle.turnStartedCh

	if err := cli.Call(ctx, protocol.MethodPlanUpdate, protocol.UpdatePlanParams{
		SessionID: noSteerSess.ID,
		Steps: []protocol.PlanStep{
			{Title: "Queued plan revision step", Status: "pending"},
		},
		SendToAgent: true,
	}, nil); err != nil {
		t.Fatalf("plan.update (send busy non-steerable): %v", err)
	}
	// Release initial busy turn -> queued plan revision prompt should drain automatically.
	noSteerHandle.releaseCh <- "end_turn"
	select {
	case p := <-noSteerHandle.turnStartedCh:
		if !strings.Contains(p, "Queued plan revision step") {
			t.Fatalf("expected queued plan revision step after busy turn, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for queued plan revision dispatch")
	}
	noSteerHandle.releaseCh <- "end_turn"
	deadline2 := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline2) {
		_, active, _ := srv.Orchestrator().SessionStateForTest(noSteerSess.ID)
		if !active {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestWorktreeBranchesAndReasoningEffortLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	repo := initGitRepo(t)
	runGitCmd(t, repo, "branch", "feat/plain")

	codexDrv := newMockDriver(protocol.HarnessCodex, false)
	ompDrv := newMockDriver(protocol.HarnessOMP, false)

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:        filepath.Join(t.TempDir(), "skein-home"),
		HostID:         "host-effort",
		LoopbackListen: "127.0.0.1:0",
		Drivers:        []adapter.Driver{codexDrv, ompDrv},
	})

	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var createdWT protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID: openRes.ID,
		Branch:    "feat/linked",
	}, &createdWT); err != nil {
		t.Fatalf("worktree.create: %v", err)
	}

	// 1. worktree.branches returns sorted BranchRef list with Current, Default, and Worktree tags.
	var branches []protocol.BranchRef
	if err := cli.Call(ctx, protocol.MethodWorktreeBranches, daemon.ProjectIDParams{ProjectID: openRes.ID}, &branches); err != nil {
		t.Fatalf("worktree.branches: %v", err)
	}
	if len(branches) != 3 {
		t.Fatalf("expected 3 branches, got %d: %+v", len(branches), branches)
	}
	if branches[0].Name != "main" || !branches[0].Current || !branches[0].IsDefault {
		t.Fatalf("unexpected branch[0]: %+v", branches[0])
	}
	if branches[1].Name != "feat/linked" || branches[1].WorktreeID != createdWT.ID {
		t.Fatalf("unexpected branch[1]: %+v", branches[1])
	}
	if branches[2].Name != "feat/plain" || branches[2].WorktreeID != "" {
		t.Fatalf("unexpected branch[2]: %+v", branches[2])
	}

	// 2. session.create applies ReasoningEffort into Session and adapter.SessionConfig.
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:       openRes.ID,
		Title:           "Effort Session",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "high",
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	if sess.Model != "gpt-5.3-codex" || sess.ReasoningEffort != "high" {
		t.Fatalf("unexpected created session model/effort: %+v", sess)
	}
	handles := codexDrv.Handles()
	if len(handles) != 1 || handles[0].cfg.ReasoningEffort != "high" {
		t.Fatalf("expected initial handle SessionConfig.ReasoningEffort=high, got %+v", handles)
	}

	// 3. Effort-only update via session.set_model (omitting model) updates live handle and store.
	var updated protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetModel, daemon.SessionSetModelParams{
		SessionID:       sess.ID,
		ReasoningEffort: "xhigh",
	}, &updated); err != nil {
		t.Fatalf("session.set_model (effort-only): %v", err)
	}
	if updated.Model != "gpt-5.3-codex" || updated.ReasoningEffort != "xhigh" {
		t.Fatalf("unexpected effort-only session result: %+v", updated)
	}
	handles[0].mu.Lock()
	gotEffort := handles[0].effort
	handles[0].mu.Unlock()
	if gotEffort != "xhigh" {
		t.Fatalf("expected live handle effort xhigh, got %q", gotEffort)
	}

	// 4. Effort update with unchanged model echoed back + combined model/effort update.
	if err := cli.Call(ctx, protocol.MethodSessionSetModel, daemon.SessionSetModelParams{
		SessionID:       sess.ID,
		Model:           "gpt-5.3-codex",
		ReasoningEffort: "low",
	}, &updated); err != nil {
		t.Fatalf("session.set_model (unchanged model + new effort): %v", err)
	}
	if updated.Model != "gpt-5.3-codex" || updated.ReasoningEffort != "low" {
		t.Fatalf("unexpected unchanged-model effort result: %+v", updated)
	}
	if err := cli.Call(ctx, protocol.MethodSessionSetModel, daemon.SessionSetModelParams{
		SessionID:       sess.ID,
		Model:           "o4-mini",
		ReasoningEffort: "medium",
	}, &updated); err != nil {
		t.Fatalf("session.set_model (model + effort): %v", err)
	}
	if updated.Model != "o4-mini" || updated.ReasoningEffort != "medium" {
		t.Fatalf("unexpected combined model+effort result: %+v", updated)
	}

	// 5. session.set_harness applies explicit ReasoningEffort and passes it to target driver.
	var switched protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID:       sess.ID,
		Harness:         protocol.HarnessOMP,
		Model:           "anthropic/claude-opus-4-6",
		ReasoningEffort: "max",
	}, &switched); err != nil {
		t.Fatalf("session.set_harness (codex->omp): %v", err)
	}
	if switched.Harness != protocol.HarnessOMP || switched.Model != "anthropic/claude-opus-4-6" || switched.ReasoningEffort != "max" {
		t.Fatalf("unexpected set_harness result: %+v", switched)
	}
	ompHandles := ompDrv.Handles()
	if len(ompHandles) != 1 || ompHandles[0].cfg.ReasoningEffort != "max" {
		t.Fatalf("expected omp handle SessionConfig.ReasoningEffort=max, got %+v", ompHandles)
	}

	// 6. session.set_harness with empty ReasoningEffort preserves existing ReasoningEffort.
	var switchedBack protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5.3-codex",
	}, &switchedBack); err != nil {
		t.Fatalf("session.set_harness (omp->codex preserve effort): %v", err)
	}
	if switchedBack.ReasoningEffort != "max" {
		t.Fatalf("expected preserved ReasoningEffort=max, got %q", switchedBack.ReasoningEffort)
	}

	// Verify SQLite persistence matches final state.
	persisted, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil || persisted.Model != "gpt-5.3-codex" || persisted.ReasoningEffort != "max" {
		t.Fatalf("persisted session mismatch: %+v err=%v", persisted, err)
	}
}
