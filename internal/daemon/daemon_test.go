package daemon_test

import (
	"bytes"
	"context"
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
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/pkg/protocol"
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

func (d *mockDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	sessCtx, cancel := context.WithCancel(context.Background())
	h := &mockSessionHandle{
		kind:           d.kind,
		cfg:            cfg,
		requireApprove: d.requireApprove,
		resumeToken:    "rtok_" + cfg.SessionID,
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
	accessMode protocol.AccessMode

	sessCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	closed  atomic.Bool
}

var (
	_ adapter.SessionHandle       = (*mockSessionHandle)(nil)
	_ adapter.ResumeTokenProvider = (*mockSessionHandle)(nil)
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
