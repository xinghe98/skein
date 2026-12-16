package daemon_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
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
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/almarelay/relaytest"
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
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

var _ adapter.Driver = (*mockDriver)(nil)

func (d *mockDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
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

	eventsCh    chan protocol.EventEnvelope
	ptyExitCh   chan daemon.PTYExitPayload
	harnessesCh chan []protocol.HarnessInfo
	rolesCh     chan []protocol.ResolvedModelRole
	heartbeatCh chan time.Time

	doneCh    chan struct{}
	closeOnce sync.Once
}

func newTestRPCClient(stream transport.Stream) *testRPCClient {
	c := &testRPCClient{
		stream:      stream,
		pending:     make(map[string]chan rpcWireFrame),
		eventsCh:    make(chan protocol.EventEnvelope, 256),
		ptyExitCh:   make(chan daemon.PTYExitPayload, 16),
		harnessesCh: make(chan []protocol.HarnessInfo, 32),
		rolesCh:     make(chan []protocol.ResolvedModelRole, 32),
		heartbeatCh: make(chan time.Time, 16),
		doneCh:      make(chan struct{}),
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
			case protocol.NotifyHarnessesUpdated:
				var payload protocol.HarnessesUpdatedPayload
				if json.Unmarshal(frame.Params, &payload) == nil {
					select {
					case c.harnessesCh <- payload.Harnesses:
					default:
					}
				}
			case protocol.NotifyRolesUpdated:
				var payload protocol.RolesUpdatedPayload
				if json.Unmarshal(frame.Params, &payload) == nil {
					select {
					case c.rolesCh <- payload.Roles:
					default:
					}
				}
			case protocol.NotifyHeartbeat:
				var payload struct {
					TS time.Time `json:"ts"`
				}
				if json.Unmarshal(frame.Params, &payload) == nil {
					select {
					case c.heartbeatCh <- payload.TS:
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

func (c *testRPCClient) WaitForHarnessesUpdated(t *testing.T, timeout time.Duration, pred func([]protocol.HarnessInfo) bool) []protocol.HarnessInfo {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case list := <-c.harnessesCh:
			if pred(list) {
				return list
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for expected harnesses.updated notification")
			return nil
		}
	}
}

func (c *testRPCClient) WaitForRolesUpdated(t *testing.T, timeout time.Duration, pred func([]protocol.ResolvedModelRole) bool) []protocol.ResolvedModelRole {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case list := <-c.rolesCh:
			if pred(list) {
				return list
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for expected roles.updated notification")
			return nil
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

func assertRPCError(t *testing.T, err error, wantCode int, wantErrCode protocol.ErrorCode) *protocol.RPCError {
	t.Helper()
	rpcErr := assertRPCErrorCode(t, err, wantErrCode)
	if rpcErr.Code != wantCode {
		t.Fatalf("Code = %d, want %d (error_code=%q msg=%q args=%+v)",
			rpcErr.Code, wantCode, rpcErr.ErrorCode, rpcErr.Message, rpcErr.Args)
	}
	return rpcErr
}

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open(:memory:): %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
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
	if sess.ID == "" || !sess.Capabilities.CanResume {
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

	// 5. Second session.create & session.archive filtering.
	var secondSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		Title:      "archived-thread",
		Harness:    protocol.HarnessCodex,
		Model:      "gpt-5-codex",
		AccessMode: protocol.AccessAsk,
	}, &secondSess); err != nil {
		t.Fatalf("session.create(second): %v", err)
	}
	if secondSess.ID == "" || secondSess.ID == sess.ID || secondSess.Title != "archived-thread" {
		t.Fatalf("unexpected second session.create result: %+v", secondSess)
	}

	if err := cli.Call(ctx, protocol.MethodSessionArchive, daemon.SessionArchiveParams{
		SessionID: secondSess.ID,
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

	relaySrv := relaytest.New(relaytest.Options{})
	t.Cleanup(relaySrv.Close)
	relayURL := relaySrv.URL()

	srv, _ := startTestServer(t, daemon.Config{
		HostID:        "host-test",
		HostName:      "workstation",
		WSSListen:     "127.0.0.1:0",
		RelayURL:      relayURL,
		RelayAutoBind: true,
	})

	localCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	// Wait for outbound E2EE Relay host agent registration on mock alma-relay.
	if !relaySrv.WaitForAgent(5 * time.Second) {
		t.Fatal("timed out waiting for outbound alma-relay agent registration")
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

	// 4a. Plaintext HTTP requests over alma-relay bridge must strictly return 403 Forbidden.
	httpClient := &http.Client{Timeout: 5 * time.Second}
	defer httpClient.CloseIdleConnections()
	plainReq, err := http.NewRequestWithContext(ctx, http.MethodGet, relaySrv.URL()+"/c/"+bundle.Relay.RouteID+"/healthz", nil)
	if err != nil {
		t.Fatalf("NewRequest plaintext relay HTTP: %v", err)
	}
	plainResp, err := httpClient.Do(plainReq)
	if err != nil {
		t.Fatalf("GET plaintext relay HTTP /healthz: %v", err)
	}
	_ = plainResp.Body.Close()
	if plainResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for plaintext HTTP over alma-relay, got %d", plainResp.StatusCode)
	}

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

	// 5. Create a second invite and pair directly over E2EE Relay (verifying MethodAuthPair on Relay).
	var bundle2 protocol.PairingBundle
	if err := localCli.Call(ctx, daemon.MethodAuthPairInvite, nil, &bundle2); err != nil {
		t.Fatalf("auth.pair_invite #2: %v", err)
	}

	relayStream2, err := transport.NewRelayDialer().Dial(ctx, transport.EndpointConfig{
		HostID:        "host-test",
		PrimaryMode:   protocol.TransportRelay,
		RelayFallback: bundle2.Relay,
	})
	if err != nil {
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

	// 5b. Concurrent multi-client multiplexing: open TWO E2EE Relay clients simultaneously
	// and verify BOTH complete auth.handshake and daemon.ping concurrently before closing either.
	relayStreamA, err := transport.NewRelayDialer().Dial(ctx, transport.EndpointConfig{
		HostID:        "host-test",
		PrimaryMode:   protocol.TransportRelay,
		RelayFallback: bundle.Relay,
	})
	if err != nil {
		t.Fatalf("RelayDialer.Dial concurrent A: %v", err)
	}
	relayCliA := newTestRPCClient(relayStreamA)
	defer func() { _ = relayCliA.Close() }()

	relayStreamB, err := transport.NewRelayDialer().Dial(ctx, transport.EndpointConfig{
		HostID:        "host-test",
		PrimaryMode:   protocol.TransportRelay,
		RelayFallback: bundle.Relay,
	})
	if err != nil {
		t.Fatalf("RelayDialer.Dial concurrent B: %v", err)
	}
	relayCliB := newTestRPCClient(relayStreamB)
	defer func() { _ = relayCliB.Close() }()

	if activeStreams := len(relaySrv.StreamIDs(bundle.Relay.RouteID)); activeStreams < 2 {
		t.Fatalf("expected at least 2 concurrent multiplexed streams on alma-relay, got %d", activeStreams)
	}

	type concurrentOutcome struct {
		name string
		err  error
	}
	concCh := make(chan concurrentOutcome, 2)
	runConcurrentClient := func(name, token string, cli *testRPCClient) {
		var hs protocol.AuthHandshakeResponse
		if err := cli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
			Token:         token,
			ClientName:    name,
			ClientVersion: "1.0.0",
			SchemaVersion: protocol.SchemaVersion,
		}, &hs); err != nil {
			concCh <- concurrentOutcome{name: name, err: fmt.Errorf("auth.handshake: %w", err)}
			return
		}
		var ping map[string]any
		if err := cli.Call(ctx, protocol.MethodDaemonPing, nil, &ping); err != nil {
			concCh <- concurrentOutcome{name: name, err: fmt.Errorf("daemon.ping: %w", err)}
			return
		}
		if pong, _ := ping["pong"].(bool); !pong {
			concCh <- concurrentOutcome{name: name, err: fmt.Errorf("expected pong=true, got %+v", ping)}
			return
		}
		concCh <- concurrentOutcome{name: name}
	}
	go runConcurrentClient("ipad-pro", pairResp1.AccessToken, relayCliA)
	go runConcurrentClient("android-phone", pairResp2.AccessToken, relayCliB)
	for i := 0; i < 2; i++ {
		out := <-concCh
		if out.err != nil {
			t.Fatalf("concurrent E2EE Relay client %s failed: %v", out.name, out.err)
		}
	}
	_ = relayCliA.Close()
	_ = relayCliB.Close()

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

	mu               sync.Mutex
	prompts          []string
	attachments      [][]protocol.ContextAttachment
	steers           []string
	failNextStartErr error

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
		CanResume:           true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func (h *controlledHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	h.mu.Lock()
	if h.failNextStartErr != nil {
		err := h.failNextStartErr
		h.failNextStartErr = nil
		h.mu.Unlock()
		return err
	}
	h.prompts = append(h.prompts, req.Prompt)
	h.attachments = append(h.attachments, slices.Clone(req.Attachments))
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

func (h *controlledHandle) Attachments() [][]protocol.ContextAttachment {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([][]protocol.ContextAttachment, len(h.attachments))
	for i := range h.attachments {
		out[i] = slices.Clone(h.attachments[i])
	}
	return out
}

func (h *controlledHandle) SetFailNextStartErr(err error) {
	h.mu.Lock()
	h.failNextStartErr = err
	h.mu.Unlock()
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

func TestDaemonUpdatePlan(t *testing.T) {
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

	// 1. Create idle session for plan.update tests.
	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		Title:      "Implement SQLite v2 migration",
		Harness:    protocol.HarnessCodex,
		Model:      "gpt-5-codex",
		AccessMode: protocol.AccessAutoEdit,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	sessHandle := drvSteer.HandleForSession(sess.ID)
	if sessHandle == nil {
		t.Fatal("expected handle for plan session")
	}

	// 2. UpdatePlan with SendToAgent=false persists EventPlanUpdated without starting a turn.
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sess.ID},
	}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodPlanUpdate, protocol.UpdatePlanParams{
		SessionID: sess.ID,
		Steps: []protocol.PlanStep{
			{Title: "Add schema migration", Status: "done"},
			{Title: "Write unit tests", Status: "in_progress"},
		},
		SendToAgent: false,
	}, nil); err != nil {
		t.Fatalf("plan.update (no send): %v", err)
	}
	planEv := cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		return env.Type == protocol.EventPlanUpdated && env.SessionID == sess.ID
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
		SessionID: sess.ID,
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
	case p := <-sessHandle.turnStartedCh:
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

// -----------------------------------------------------------------------------
// Dynamic ModelCatalogManager, harness.refresh_models, & Live Observer Tests
// -----------------------------------------------------------------------------

type discoverableTestDriver struct {
	kind        protocol.HarnessKind
	displayName string
	timeout     time.Duration

	available     atomic.Bool
	probeCalls    atomic.Int32
	discoverCalls atomic.Int32

	mu                   sync.Mutex
	fp                   string
	fpFn                 func(context.Context) (string, error)
	discoverFn           func(context.Context) (adapter.ModelDiscoveryResult, error)
	initialSessionModels []protocol.ModelInfo
	handles              []*observableTestHandle
}

func newDiscoverableTestDriver(kind protocol.HarnessKind, fp string) *discoverableTestDriver {
	d := &discoverableTestDriver{
		kind:        kind,
		displayName: "Discoverable " + string(kind),
		timeout:     5 * time.Second,
		fp:          fp,
	}
	d.available.Store(true)
	return d
}

var (
	_ adapter.Driver          = (*discoverableTestDriver)(nil)
	_ adapter.ModelDiscoverer = (*discoverableTestDriver)(nil)
)

func (d *discoverableTestDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *discoverableTestDriver) DiscoveryTimeout() time.Duration {
	if d.timeout <= 0 {
		return 5 * time.Second
	}
	return d.timeout
}

func (d *discoverableTestDriver) SetFingerprint(fp string) {
	d.mu.Lock()
	d.fp = fp
	d.mu.Unlock()
}

func (d *discoverableTestDriver) SetDiscoverFn(fn func(context.Context) (adapter.ModelDiscoveryResult, error)) {
	d.mu.Lock()
	d.discoverFn = fn
	d.mu.Unlock()
}

func (d *discoverableTestDriver) SetInitialSessionModels(models []protocol.ModelInfo) {
	d.mu.Lock()
	d.initialSessionModels = slices.Clone(models)
	d.mu.Unlock()
}

func (d *discoverableTestDriver) Handles() []*observableTestHandle {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.handles)
}

func (d *discoverableTestDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	d.probeCalls.Add(1)
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: d.displayName,
		Available:   d.available.Load(),
		Version:     "dyn-1.0.0",
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

func (d *discoverableTestDriver) ContextFingerprint(ctx context.Context) (string, error) {
	d.mu.Lock()
	fn := d.fpFn
	fp := d.fp
	d.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return fp, nil
}

func (d *discoverableTestDriver) DiscoverModels(ctx context.Context) (adapter.ModelDiscoveryResult, error) {
	d.discoverCalls.Add(1)
	d.mu.Lock()
	fn := d.discoverFn
	fp := d.fp
	d.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return adapter.ModelDiscoveryResult{
		ContextHash: fp,
		FetchedAt:   time.Now().UTC(),
	}, nil
}

func (d *discoverableTestDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	d.mu.Lock()
	initial := slices.Clone(d.initialSessionModels)
	h := &observableTestHandle{
		kind:        d.kind,
		cfg:         cfg,
		resumeToken: "rtok_" + cfg.SessionID,
		discovered:  initial,
	}
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

type observableTestHandle struct {
	kind        protocol.HarnessKind
	cfg         adapter.SessionConfig
	resumeToken string

	mu         sync.Mutex
	discovered []protocol.ModelInfo
	onChanged  func([]protocol.ModelInfo)
	closed     atomic.Bool
}

var (
	_ adapter.SessionHandle        = (*observableTestHandle)(nil)
	_ adapter.ResumeTokenProvider  = (*observableTestHandle)(nil)
	_ adapter.ModelCatalogObserver = (*observableTestHandle)(nil)
)

func (h *observableTestHandle) Kind() protocol.HarnessKind { return h.kind }

func (h *observableTestHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func (h *observableTestHandle) ResumeToken() string { return h.resumeToken }

func (h *observableTestHandle) DiscoveredModels() []protocol.ModelInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.discovered)
}

func (h *observableTestHandle) SetOnModelsChanged(fn func([]protocol.ModelInfo)) {
	h.mu.Lock()
	h.onChanged = fn
	h.mu.Unlock()
}

func (h *observableTestHandle) EmitModelsChanged(models []protocol.ModelInfo) {
	h.mu.Lock()
	h.discovered = slices.Clone(models)
	fn := h.onChanged
	h.mu.Unlock()
	if fn != nil {
		fn(slices.Clone(models))
	}
}

func (h *observableTestHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	_ = h.cfg.Sink.Emit(ctx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
		TurnID:     req.TurnID,
		StopReason: "end_turn",
	})
	return nil
}

func (h *observableTestHandle) SteerTurn(context.Context, adapter.SteerRequest) error { return nil }
func (h *observableTestHandle) CancelTurn(context.Context, string) error        { return nil }
func (h *observableTestHandle) SetModel(context.Context, string) error          { return nil }
func (h *observableTestHandle) SetAccessMode(context.Context, protocol.AccessMode) error {
	return nil
}
func (h *observableTestHandle) Close() error {
	h.closed.Store(true)
	return nil
}

func findHarnessInfo(list []protocol.HarnessInfo, kind protocol.HarnessKind) (protocol.HarnessInfo, bool) {
	for _, h := range list {
		if h.Kind == kind {
			return h, true
		}
	}
	return protocol.HarnessInfo{}, false
}

func TestModelCatalogManager_FastNonBlockingProbeSingleflightAndAsyncPush(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	const fpHash = "a1b2c3d4e5f60001"
	drv := newDiscoverableTestDriver(protocol.HarnessCodex, fpHash)

	discoverStarted := make(chan struct{}, 2)
	discoverGate := make(chan struct{})
	wantModels := []protocol.ModelInfo{
		{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", Default: true, Efforts: []string{"low", "medium", "high"}},
		{ID: "o4-mini", DisplayName: "o4-mini"},
	}
	drv.SetDiscoverFn(func(dctx context.Context) (adapter.ModelDiscoveryResult, error) {
		select {
		case discoverStarted <- struct{}{}:
		default:
		}
		select {
		case <-discoverGate:
		case <-dctx.Done():
			return adapter.ModelDiscoveryResult{}, dctx.Err()
		}
		return adapter.ModelDiscoveryResult{
			Models:      wantModels,
			ContextHash: fpHash,
			FetchedAt:   time.Now().UTC(),
		}, nil
	})

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:            homeDir,
		HostID:             "host-catalog-fast",
		LoopbackListen:     "127.0.0.1:0",
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})

	// Two concurrent handshakes MUST return immediately with CatalogStatus="loading"
	// while coalescing into a single background DiscoverModels call.
	start := time.Now()
	var (
		wg  sync.WaitGroup
		hs1 protocol.AuthHandshakeResponse
		hs2 protocol.AuthHandshakeResponse
		c1  *testRPCClient
		c2  *testRPCClient
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		c1, hs1 = dialAndHandshake(t, ctx, srv, srv.LocalToken())
	}()
	go func() {
		defer wg.Done()
		c2, hs2 = dialAndHandshake(t, ctx, srv, srv.LocalToken())
	}()
	wg.Wait()
	elapsed := time.Since(start)
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("expected fast non-blocking ProbeAll/handshake, took %s", elapsed)
	}

	for idx, hs := range []protocol.AuthHandshakeResponse{hs1, hs2} {
		hi, ok := findHarnessInfo(hs.Harnesses, protocol.HarnessCodex)
		if !ok {
			t.Fatalf("client %d missing codex harness in handshake: %+v", idx+1, hs.Harnesses)
		}
		if !hi.Available || hi.CatalogStatus != daemon.CatalogStatusLoading || len(hi.Models) != 0 {
			t.Fatalf("client %d expected available + loading + empty models, got %+v", idx+1, hi)
		}
	}

	// Ensure background discovery started and deduplicated to exactly 1 subprocess.
	select {
	case <-discoverStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for background DiscoverModels start")
	}
	if got := drv.discoverCalls.Load(); got != 1 {
		t.Fatalf("expected singleflight deduplication (1 DiscoverModels call), got %d", got)
	}

	// Unblock discovery and confirm BOTH connected clients receive NotifyHarnessesUpdated.
	close(discoverGate)
	for idx, cli := range []*testRPCClient{c1, c2} {
		harnesses := cli.WaitForHarnessesUpdated(t, 3*time.Second, func(list []protocol.HarnessInfo) bool {
			hi, ok := findHarnessInfo(list, protocol.HarnessCodex)
			return ok && hi.CatalogStatus == daemon.CatalogStatusReady && len(hi.Models) == 2
		})
		hi, _ := findHarnessInfo(harnesses, protocol.HarnessCodex)
		if hi.Models[0].ID != "gpt-5.3-codex" || len(hi.Models[0].Efforts) != 3 || hi.ModelsFetchedAt == nil {
			t.Fatalf("client %d unexpected pushed HarnessInfo: %+v", idx+1, hi)
		}
	}

	// Verify atomic disk cache written to <homeDir>/model-catalogs/<harness>/<hash>.json.
	cachePath := filepath.Join(homeDir, "model-catalogs", string(protocol.HarnessCodex), fpHash+".json")
	fi, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("expected atomic disk cache file at %q: %v", cachePath, err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 disk cache permissions, got %o", fi.Mode().Perm())
	}

	// Subsequent handshake hits fresh memory cache without spawning another DiscoverModels call.
	_, hs3 := dialAndHandshake(t, ctx, srv, srv.LocalToken())
	hi3, ok := findHarnessInfo(hs3.Harnesses, protocol.HarnessCodex)
	if !ok || hi3.CatalogStatus != daemon.CatalogStatusReady || len(hi3.Models) != 2 {
		t.Fatalf("expected cached ready catalog on subsequent handshake, got %+v", hi3)
	}
	if got := drv.discoverCalls.Load(); got != 1 {
		t.Fatalf("expected fresh cache hit with 0 extra DiscoverModels calls, got %d", got)
	}
}

func dialAndHandshake(t *testing.T, ctx context.Context, srv *daemon.Server, token string) (*testRPCClient, protocol.AuthHandshakeResponse) {
	t.Helper()
	cli := dialLocalRPC(t, ctx, srv, token)
	var hs protocol.AuthHandshakeResponse
	if err := cli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         token,
		ClientName:    "catalog-test",
		ClientVersion: "1.0.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hs); err != nil {
		t.Fatalf("auth.handshake: %v", err)
	}
	return cli, hs
}

func TestModelCatalogManager_DiskHydrationFingerprintInvalidationAndCredentialRaceGuard(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	drv := newDiscoverableTestDriver(protocol.HarnessCodex, "hash-v1")
	drv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{
			Models:      []protocol.ModelInfo{{ID: "model-v1", DisplayName: "Model V1"}},
			ContextHash: "hash-v1",
			FetchedAt:   time.Now().UTC(),
		}, nil
	})

	// 1. First manager populates disk cache under hash-v1.json.
	mgr1 := daemon.NewModelCatalogManager(homeDir, nil)
	defer mgr1.Close()
	snap1, err := mgr1.Refresh(ctx, protocol.HarnessCodex, drv, true)
	if err != nil {
		t.Fatalf("mgr1.Refresh: %v", err)
	}
	if snap1.Status != daemon.CatalogStatusReady || len(snap1.Models) != 1 || snap1.Models[0].ID != "model-v1" {
		t.Fatalf("unexpected mgr1 snapshot: %+v", snap1)
	}
	hash1File := filepath.Join(homeDir, "model-catalogs", "codex", "hash-v1.json")
	if _, err := os.Stat(hash1File); err != nil {
		t.Fatalf("expected hash-v1.json on disk: %v", err)
	}

	// 2. Cold-start second manager hydrates synchronously from hash-v1.json with ZERO DiscoverModels calls.
	drv.discoverCalls.Store(0)
	mgr2 := daemon.NewModelCatalogManager(homeDir, nil)
	defer mgr2.Close()
	snap2 := mgr2.SnapshotAndTriggerAsync(ctx, protocol.HarnessCodex, drv)
	if snap2.Status != daemon.CatalogStatusReady || len(snap2.Models) != 1 || snap2.Models[0].ID != "model-v1" {
		t.Fatalf("expected instant disk-cache hydration, got %+v", snap2)
	}
	if got := drv.discoverCalls.Load(); got != 0 {
		t.Fatalf("expected 0 DiscoverModels calls on warm disk hit, got %d", got)
	}

	// 3. Fingerprint change invalidates old models, writes hash-v2.json, and prunes hash-v1.json.
	drv.SetFingerprint("hash-v2")
	drv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{
			Models:      []protocol.ModelInfo{{ID: "model-v2", DisplayName: "Model V2"}},
			ContextHash: "hash-v2",
			FetchedAt:   time.Now().UTC(),
		}, nil
	})
	snap3, err := mgr2.Refresh(ctx, protocol.HarnessCodex, drv, false)
	if err != nil {
		t.Fatalf("mgr2.Refresh(hash-v2): %v", err)
	}
	if snap3.Status != daemon.CatalogStatusReady || len(snap3.Models) != 1 || snap3.Models[0].ID != "model-v2" {
		t.Fatalf("unexpected hash-v2 snapshot: %+v", snap3)
	}
	if _, err := os.Stat(hash1File); !os.IsNotExist(err) {
		t.Fatalf("expected stale hash-v1.json pruned after hash-v2 commit, stat err=%v", err)
	}
	hash2File := filepath.Join(homeDir, "model-catalogs", "codex", "hash-v2.json")
	if _, err := os.Stat(hash2File); err != nil {
		t.Fatalf("expected hash-v2.json on disk: %v", err)
	}

	// 4. Credential-race guard: fingerprint changes mid-flight during DiscoverModels -> discard attempt 1 and retry once!
	drv.SetFingerprint("hash-race-1")
	drv.discoverCalls.Store(0)
	var attempt atomic.Int32
	drv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		n := attempt.Add(1)
		if n == 1 {
			// Simulate user switching credentials/auth file while attempt 1 is in flight!
			drv.SetFingerprint("hash-race-2")
			return adapter.ModelDiscoveryResult{
				Models:      []protocol.ModelInfo{{ID: "stale-midflight-model"}},
				ContextHash: "hash-race-1",
				FetchedAt:   time.Now().UTC(),
			}, nil
		}
		return adapter.ModelDiscoveryResult{
			Models:      []protocol.ModelInfo{{ID: "fresh-post-race-model"}},
			ContextHash: "hash-race-2",
			FetchedAt:   time.Now().UTC(),
		}, nil
	})

	snapRace, err := mgr2.Refresh(ctx, protocol.HarnessCodex, drv, true)
	if err != nil {
		t.Fatalf("mgr2.Refresh(credential-race): %v", err)
	}
	if drv.discoverCalls.Load() != 2 {
		t.Fatalf("expected exactly 2 DiscoverModels calls (discard + retry once), got %d", drv.discoverCalls.Load())
	}
	if snapRace.Status != daemon.CatalogStatusReady || len(snapRace.Models) != 1 || snapRace.Models[0].ID != "fresh-post-race-model" {
		t.Fatalf("expected post-race model committed, got %+v", snapRace)
	}
	race2File := filepath.Join(homeDir, "model-catalogs", "codex", "hash-race-2.json")
	if _, err := os.Stat(race2File); err != nil {
		t.Fatalf("expected hash-race-2.json written on disk: %v", err)
	}
	if _, err := os.Stat(hash2File); !os.IsNotExist(err) {
		t.Fatalf("expected old hash-v2.json pruned, stat err=%v", err)
	}
}

func TestModelCatalogManager_StaleRetentionAuthInvalidationAndCooldowns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	getNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	mgr := daemon.NewModelCatalogManager(homeDir, nil)
	defer mgr.Close()
	mgr.SetNowFunc(getNow)

	drv := newDiscoverableTestDriver(protocol.HarnessCodex, "fp-auth-1")
	drv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{
			Models:      []protocol.ModelInfo{{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex"}},
			ContextHash: "fp-auth-1",
			FetchedAt:   getNow(),
		}, nil
	})

	// 1. Seed fresh catalog at t0.
	snap, err := mgr.Refresh(ctx, protocol.HarnessCodex, drv, true)
	if err != nil || snap.Status != daemon.CatalogStatusReady || len(snap.Models) != 1 {
		t.Fatalf("initial Refresh failed: snap=%+v err=%v", snap, err)
	}
	cacheFile := filepath.Join(homeDir, "model-catalogs", "codex", "fp-auth-1.json")
	if _, err := os.Stat(cacheFile); err != nil {
		t.Fatalf("expected cache file %q: %v", cacheFile, err)
	}

	// 2. Advance past 60s TTL and fail with transient timeout -> preserve stale models + disk cache!
	advance(65 * time.Second)
	drv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
			Code: adapter.CatalogFailTimeout,
			Err:  errors.New("codex rpc timed out"),
		}
	})
	staleSnap, _ := mgr.Refresh(ctx, protocol.HarnessCodex, drv, false)
	if staleSnap.Status != daemon.CatalogStatusStale || len(staleSnap.Models) != 1 || staleSnap.Models[0].ID != "gpt-5.3-codex" {
		t.Fatalf("expected stale retention on transient timeout, got %+v", staleSnap)
	}
	if !strings.Contains(staleSnap.Error, "timed out") {
		t.Fatalf("expected timeout error captured on stale snapshot, got %+v", staleSnap)
	}
	if _, err := os.Stat(cacheFile); err != nil {
		t.Fatalf("expected disk cache retained on transient failure: %v", err)
	}

	// 3. Within 10s transient cooldown -> SnapshotAndTriggerAsync must NOT spawn another discovery.
	callsBeforeCooldown := drv.discoverCalls.Load()
	advance(5 * time.Second)
	coolSnap := mgr.SnapshotAndTriggerAsync(ctx, protocol.HarnessCodex, drv)
	if coolSnap.Status != daemon.CatalogStatusStale || len(coolSnap.Models) != 1 {
		t.Fatalf("expected stale cached snapshot during 10s cooldown, got %+v", coolSnap)
	}
	time.Sleep(40 * time.Millisecond)
	if drv.discoverCalls.Load() != callsBeforeCooldown {
		t.Fatalf("expected transient cooldown to suppress discovery; before=%d after=%d", callsBeforeCooldown, drv.discoverCalls.Load())
	}

	// 4. Advance past 10s transient cooldown and return auth_required -> IMMEDIATELY wipe memory + disk!
	advance(6 * time.Second)
	drv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
			Code: adapter.CatalogFailAuthRequired,
			Err:  errors.New("please run codex login"),
		}
	})
	authSnap, _ := mgr.Refresh(ctx, protocol.HarnessCodex, drv, false)
	if authSnap.Status != daemon.CatalogStatusAuthRequired || len(authSnap.Models) != 0 {
		t.Fatalf("expected immediate model clear + auth_required status, got %+v", authSnap)
	}
	if _, err := os.Stat(cacheFile); !os.IsNotExist(err) {
		t.Fatalf("expected disk cache immediately deleted on auth_required, stat err=%v", err)
	}

	// 5. Within 60s permanent cooldown for SAME fingerprint -> suppressed.
	callsAfterAuthFail := drv.discoverCalls.Load()
	advance(30 * time.Second)
	coolAuthSnap := mgr.SnapshotAndTriggerAsync(ctx, protocol.HarnessCodex, drv)
	if coolAuthSnap.Status != daemon.CatalogStatusAuthRequired || len(coolAuthSnap.Models) != 0 {
		t.Fatalf("expected auth_required during 60s permanent cooldown, got %+v", coolAuthSnap)
	}
	time.Sleep(40 * time.Millisecond)
	if drv.discoverCalls.Load() != callsAfterAuthFail {
		t.Fatalf("expected 60s permanent cooldown to suppress discovery; before=%d after=%d", callsAfterAuthFail, drv.discoverCalls.Load())
	}

	// 6. Fingerprint changes (user logged in!) -> permanent cooldown is bypassed immediately!
	drv.SetFingerprint("fp-auth-2")
	drv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{
			Models:      []protocol.ModelInfo{{ID: "gpt-5.4-codex", DisplayName: "GPT-5.4 Codex"}},
			ContextHash: "fp-auth-2",
			FetchedAt:   getNow(),
		}, nil
	})
	recoveredSnap, err := mgr.Refresh(ctx, protocol.HarnessCodex, drv, false)
	if err != nil || recoveredSnap.Status != daemon.CatalogStatusReady || len(recoveredSnap.Models) != 1 || recoveredSnap.Models[0].ID != "gpt-5.4-codex" {
		t.Fatalf("expected immediate recovery after fingerprint change, got snap=%+v err=%v", recoveredSnap, err)
	}
	cacheFile2 := filepath.Join(homeDir, "model-catalogs", "codex", "fp-auth-2.json")
	if _, err := os.Stat(cacheFile2); err != nil {
		t.Fatalf("expected cache file %q: %v", cacheFile2, err)
	}

	// 7. Missing executable also wipes memory + disk immediately with status="error".
	advance(65 * time.Second)
	drv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
			Code: adapter.CatalogFailMissingExecutable,
			Err:  errors.New("codex binary missing"),
		}
	})
	missingSnap, _ := mgr.Refresh(ctx, protocol.HarnessCodex, drv, false)
	if missingSnap.Status != daemon.CatalogStatusError || len(missingSnap.Models) != 0 {
		t.Fatalf("expected immediate wipe + error status on missing_executable, got %+v", missingSnap)
	}
	if _, err := os.Stat(cacheFile2); !os.IsNotExist(err) {
		t.Fatalf("expected disk cache deleted on missing_executable, stat err=%v", err)
	}
}

func TestModelCatalogManager_RefreshRPC_LiveObserverHarvesting_AndPrewarmShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repo := initGitRepo(t)
	homeDir := filepath.Join(t.TempDir(), "skein-home")

	codexDrv := newDiscoverableTestDriver(protocol.HarnessCodex, "fp-codex-rpc")
	codexDrv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{
			Models:      []protocol.ModelInfo{{ID: "codex-discovered", DisplayName: "Codex Discovered"}},
			ContextHash: "fp-codex-rpc",
			FetchedAt:   time.Now().UTC(),
		}, nil
	})
	codexDrv.SetInitialSessionModels([]protocol.ModelInfo{
		{ID: "codex-live-initial", DisplayName: "Codex Live Initial"},
	})

	ompGate := make(chan struct{})
	ompStarted := make(chan struct{}, 2)
	ompDrv := newDiscoverableTestDriver(protocol.HarnessOMP, "fp-omp-rpc")
	ompDrv.SetDiscoverFn(func(dctx context.Context) (adapter.ModelDiscoveryResult, error) {
		select {
		case ompStarted <- struct{}{}:
		default:
		}
		select {
		case <-ompGate:
		case <-dctx.Done():
			return adapter.ModelDiscoveryResult{}, dctx.Err()
		}
		return adapter.ModelDiscoveryResult{
			Models:      []protocol.ModelInfo{{ID: "omp-discovered", DisplayName: "OMP Discovered"}},
			ContextHash: "fp-omp-rpc",
			FetchedAt:   time.Now().UTC(),
		}, nil
	})
	ompDrv.SetInitialSessionModels([]protocol.ModelInfo{
		{ID: "omp-live-initial", DisplayName: "OMP Live Initial"},
	})

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:            homeDir,
		HostID:             "host-catalog-rpc",
		LoopbackListen:     "127.0.0.1:0",
		Drivers:            []adapter.Driver{codexDrv, ompDrv},
		SkipCatalogPrewarm: true,
	})

	cli, _ := dialAndHandshake(t, ctx, srv, srv.LocalToken())
	// Wait for handshake-triggered async discovery of codex to finish, while omp stays blocked on ompGate.
	cli.WaitForHarnessesUpdated(t, 3*time.Second, func(list []protocol.HarnessInfo) bool {
		hi, ok := findHarnessInfo(list, protocol.HarnessCodex)
		return ok && hi.CatalogStatus == daemon.CatalogStatusReady && len(hi.Models) == 1 && hi.Models[0].ID == "codex-discovered"
	})

	// 1. harness.refresh_models for single harness with force=true re-queries even within 60s TTL.
	codexDrv.SetDiscoverFn(func(context.Context) (adapter.ModelDiscoveryResult, error) {
		return adapter.ModelDiscoveryResult{
			Models:      []protocol.ModelInfo{{ID: "codex-refreshed", DisplayName: "Codex Refreshed"}},
			ContextHash: "fp-codex-rpc",
			FetchedAt:   time.Now().UTC(),
		}, nil
	})
	var refreshedSingle []protocol.HarnessInfo
	if err := cli.Call(ctx, protocol.MethodHarnessRefreshModels, protocol.RefreshHarnessModelsParams{
		Harness: protocol.HarnessCodex,
		Force:   true,
	}, &refreshedSingle); err != nil {
		t.Fatalf("harness.refresh_models(codex, force=true): %v", err)
	}
	hiCodex, ok := findHarnessInfo(refreshedSingle, protocol.HarnessCodex)
	if !ok || hiCodex.CatalogStatus != daemon.CatalogStatusReady || len(hiCodex.Models) != 1 || hiCodex.Models[0].ID != "codex-refreshed" {
		t.Fatalf("unexpected single harness refresh result: %+v", hiCodex)
	}

	// 2. harness.refresh_models with empty harness refreshes all discoverable harnesses in parallel.
	<-ompStarted
	close(ompGate)
	var refreshedAll []protocol.HarnessInfo
	if err := cli.Call(ctx, protocol.MethodHarnessRefreshModels, protocol.RefreshHarnessModelsParams{
		Force: true,
	}, &refreshedAll); err != nil {
		t.Fatalf("harness.refresh_models(all, force=true): %v", err)
	}
	hiOMP, ok := findHarnessInfo(refreshedAll, protocol.HarnessOMP)
	if !ok || hiOMP.CatalogStatus != daemon.CatalogStatusReady || len(hiOMP.Models) != 1 || hiOMP.Models[0].ID != "omp-discovered" {
		t.Fatalf("unexpected all-harness refresh OMP result: %+v", hiOMP)
	}

	// 3. Invalid harness returns structured ErrInvalidParams.
	errInvalid := cli.Call(ctx, protocol.MethodHarnessRefreshModels, protocol.RefreshHarnessModelsParams{
		Harness: protocol.HarnessKind("does-not-exist"),
		Force:   true,
	}, nil)
	assertRPCErrorCode(t, errInvalid, protocol.ErrInvalidParams)

	// 4. Live-session ModelCatalogObserver harvesting on CreateSession, runtime SetOnModelsChanged,
	// SetHarness, and MoveWorktree!
	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Live Harvest Session",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	// Initial DiscoveredModels() from Codex live session must be harvested & broadcast!
	cli.WaitForHarnessesUpdated(t, 3*time.Second, func(list []protocol.HarnessInfo) bool {
		hi, ok := findHarnessInfo(list, protocol.HarnessCodex)
		return ok && len(hi.Models) == 1 && hi.Models[0].ID == "codex-live-initial"
	})

	// Runtime SetOnModelsChanged callback from live session must update catalog & broadcast!
	codexHandles := codexDrv.Handles()
	if len(codexHandles) != 1 {
		t.Fatalf("expected 1 codex handle, got %d", len(codexHandles))
	}
	codexHandles[0].EmitModelsChanged([]protocol.ModelInfo{
		{ID: "codex-live-runtime", DisplayName: "Codex Live Runtime"},
	})
	cli.WaitForHarnessesUpdated(t, 3*time.Second, func(list []protocol.HarnessInfo) bool {
		hi, ok := findHarnessInfo(list, protocol.HarnessCodex)
		return ok && len(hi.Models) == 1 && hi.Models[0].ID == "codex-live-runtime"
	})

	// SetHarness -> OMP harvests OMP handle's initial DiscoveredModels().
	var switched protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: sess.ID,
		Harness:   protocol.HarnessOMP,
	}, &switched); err != nil {
		t.Fatalf("session.set_harness: %v", err)
	}
	cli.WaitForHarnessesUpdated(t, 3*time.Second, func(list []protocol.HarnessInfo) bool {
		hi, ok := findHarnessInfo(list, protocol.HarnessOMP)
		return ok && len(hi.Models) == 1 && hi.Models[0].ID == "omp-live-initial"
	})

	// MoveWorktree creates a new OMP handle and re-attaches SetOnModelsChanged observer.
	var moved protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionMoveWorktree, protocol.MoveSessionWorktreeParams{
		SessionID:      sess.ID,
		CreateWorktree: true,
		BaseBranch:     "main",
	}, &moved); err != nil {
		t.Fatalf("session.move_worktree: %v", err)
	}
	ompHandles := ompDrv.Handles()
	if len(ompHandles) < 2 {
		t.Fatalf("expected new omp handle after move_worktree, got %d", len(ompHandles))
	}
	ompHandles[len(ompHandles)-1].EmitModelsChanged([]protocol.ModelInfo{
		{ID: "omp-live-moved", DisplayName: "OMP Live Moved"},
	})
	cli.WaitForHarnessesUpdated(t, 3*time.Second, func(list []protocol.HarnessInfo) bool {
		hi, ok := findHarnessInfo(list, protocol.HarnessOMP)
		return ok && len(hi.Models) == 1 && hi.Models[0].ID == "omp-live-moved"
	})

	// 5. Server.Start background prewarm kicks off automatically and Shutdown cancels in-flight cleanly.
	prewarmStarted := make(chan struct{}, 1)
	prewarmCanceled := make(chan struct{}, 1)
	prewarmDrv := newDiscoverableTestDriver(protocol.HarnessCodex, "fp-prewarm")
	prewarmDrv.SetDiscoverFn(func(dctx context.Context) (adapter.ModelDiscoveryResult, error) {
		select {
		case prewarmStarted <- struct{}{}:
		default:
		}
		<-dctx.Done()
		select {
		case prewarmCanceled <- struct{}{}:
		default:
		}
		return adapter.ModelDiscoveryResult{}, dctx.Err()
	})
	srv2, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:        filepath.Join(t.TempDir(), "skein-prewarm"),
		HostID:         "host-prewarm",
		LoopbackListen: "127.0.0.1:0",
		Drivers:        []adapter.Driver{prewarmDrv},
	})
	if err != nil {
		t.Fatalf("NewServer(prewarm): %v", err)
	}
	if err := srv2.Start(ctx); err != nil {
		t.Fatalf("srv2.Start: %v", err)
	}
	select {
	case <-prewarmStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Server.Start automatic PrewarmModelCatalogs")
	}
	shutStart := time.Now()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer shutCancel()
	if err := srv2.Shutdown(shutCtx); err != nil {
		t.Fatalf("srv2.Shutdown with in-flight prewarm: %v", err)
	}
	if time.Since(shutStart) > 2*time.Second {
		t.Fatalf("srv2.Shutdown hung waiting for prewarm discovery (%s)", time.Since(shutStart))
	}
	select {
	case <-prewarmCanceled:
	case <-time.After(time.Second):
		t.Fatal("expected in-flight prewarm discovery context to be canceled on Shutdown")
	}
}

// -----------------------------------------------------------------------------
// Wave 2 Slice 2B: worktree.files + session.commands + EventCommandsUpdated
// -----------------------------------------------------------------------------

type commandTestDriver struct {
	kind          protocol.HarnessKind
	discoverCalls atomic.Int32

	mu          sync.Mutex
	initialCmds []protocol.SlashCommand
	discoverFn  func(ctx context.Context, cwd string) ([]protocol.SlashCommand, error)
	handles     []*commandTestHandle
}

func newCommandTestDriver(kind protocol.HarnessKind) *commandTestDriver {
	return &commandTestDriver{kind: kind}
}

var (
	_ adapter.Driver            = (*commandTestDriver)(nil)
	_ adapter.CommandDiscoverer = (*commandTestDriver)(nil)
)

func (d *commandTestDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *commandTestDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "Cmd " + string(d.kind),
		Available:   true,
		Version:     "cmd-1.0.0",
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

func (d *commandTestDriver) SetInitialCommands(cmds []protocol.SlashCommand) {
	d.mu.Lock()
	d.initialCmds = adapter.CloneSlashCommands(cmds)
	d.mu.Unlock()
}

func (d *commandTestDriver) SetDiscoverFn(fn func(ctx context.Context, cwd string) ([]protocol.SlashCommand, error)) {
	d.mu.Lock()
	d.discoverFn = fn
	d.mu.Unlock()
}

func (d *commandTestDriver) Handles() []*commandTestHandle {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.handles)
}

func (d *commandTestDriver) DiscoverCommands(ctx context.Context, cwd string) ([]protocol.SlashCommand, error) {
	d.discoverCalls.Add(1)
	d.mu.Lock()
	fn := d.discoverFn
	d.mu.Unlock()
	if fn != nil {
		return fn(ctx, cwd)
	}
	return []protocol.SlashCommand{}, nil
}

func (d *commandTestDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	d.mu.Lock()
	initial := adapter.CloneSlashCommands(d.initialCmds)
	h := &commandTestHandle{
		kind:        d.kind,
		cfg:         cfg,
		resumeToken: "rtok_cmd_" + cfg.SessionID,
		commands:    initial,
	}
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

type commandTestHandle struct {
	kind        protocol.HarnessKind
	cfg         adapter.SessionConfig
	resumeToken string

	mu        sync.Mutex
	commands  []protocol.SlashCommand
	onChanged func([]protocol.SlashCommand)
	closed    atomic.Bool
}

var (
	_ adapter.SessionHandle          = (*commandTestHandle)(nil)
	_ adapter.ResumeTokenProvider    = (*commandTestHandle)(nil)
	_ adapter.CommandCatalogObserver = (*commandTestHandle)(nil)
)

func (h *commandTestHandle) Kind() protocol.HarnessKind { return h.kind }

func (h *commandTestHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func (h *commandTestHandle) ResumeToken() string { return h.resumeToken }

func (h *commandTestHandle) DiscoveredCommands() []protocol.SlashCommand {
	h.mu.Lock()
	defer h.mu.Unlock()
	return adapter.CloneSlashCommands(h.commands)
}

func (h *commandTestHandle) SetOnCommandsChanged(fn func([]protocol.SlashCommand)) {
	h.mu.Lock()
	h.onChanged = fn
	h.mu.Unlock()
}

func (h *commandTestHandle) EmitCommandsChanged(cmds []protocol.SlashCommand) {
	h.mu.Lock()
	h.commands = adapter.CloneSlashCommands(cmds)
	fn := h.onChanged
	h.mu.Unlock()
	if fn != nil {
		fn(adapter.CloneSlashCommands(cmds))
	}
}

func (h *commandTestHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	_ = h.cfg.Sink.Emit(ctx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
		TurnID:     req.TurnID,
		StopReason: "end_turn",
	})
	return nil
}

func (h *commandTestHandle) SteerTurn(context.Context, adapter.SteerRequest) error { return nil }
func (h *commandTestHandle) CancelTurn(context.Context, string) error              { return nil }
func (h *commandTestHandle) SetModel(context.Context, string) error                { return nil }
func (h *commandTestHandle) SetAccessMode(context.Context, protocol.AccessMode) error {
	return nil
}
func (h *commandTestHandle) Close() error {
	h.closed.Store(true)
	return nil
}

func TestWorktreeFilesRPC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repo := initGitRepo(t)

	// Add tracked, untracked, and .gitignore-excluded files in main repo.
	if err := os.MkdirAll(filepath.Join(repo, "cmd", "app"), 0o755); err != nil {
		t.Fatalf("mkdir cmd/app: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o755); err != nil {
		t.Fatalf("mkdir docs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("*.log\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "cmd", "app", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	runGitCmd(t, repo, "add", ".gitignore", "cmd/app/main.go")
	runGitCmd(t, repo, "commit", "-m", "feat: add app files")

	// Untracked non-ignored file + ignored file.
	if err := os.WriteFile(filepath.Join(repo, "docs", "guide.md"), []byte("# Guide\n"), 0o644); err != nil {
		t.Fatalf("write docs/guide.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "debug.log"), []byte("ignored\n"), 0o644); err != nil {
		t.Fatalf("write debug.log: %v", err)
	}

	srv, _ := startTestServer(t, daemon.Config{
		HostID:             "host-wt-files",
		LoopbackListen:     "127.0.0.1:0",
		Drivers:            []adapter.Driver{newMockDriver(protocol.HarnessCodex, false)},
		SkipCatalogPrewarm: true,
	})
	cli, _ := dialAndHandshake(t, ctx, srv, srv.LocalToken())

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// 1. Project-scoped query returns tracked + untracked files and excludes ignored files.
	var projFiles protocol.ListWorktreeFilesResult
	if err := cli.Call(ctx, protocol.MethodWorktreeFiles, protocol.ListWorktreeFilesParams{
		ProjectID: openRes.ID,
	}, &projFiles); err != nil {
		t.Fatalf("worktree.files(project): %v", err)
	}
	if projFiles.WorktreeID != "" {
		t.Fatalf("expected empty worktree_id for project-scoped listing, got %q", projFiles.WorktreeID)
	}
	if projFiles.Truncated {
		t.Fatalf("expected truncated=false, got true")
	}
	for _, want := range []string{"README.md", ".gitignore", "cmd/app/main.go", "docs/guide.md"} {
		if !slices.Contains(projFiles.Files, want) {
			t.Fatalf("expected %q in files %v", want, projFiles.Files)
		}
	}
	if slices.Contains(projFiles.Files, "debug.log") {
		t.Fatalf("expected gitignored debug.log to be excluded from %v", projFiles.Files)
	}

	// 2. Query + limit + truncation behavior.
	var queryRes protocol.ListWorktreeFilesResult
	if err := cli.Call(ctx, protocol.MethodWorktreeFiles, protocol.ListWorktreeFilesParams{
		ProjectID: openRes.ID,
		Query:     "main.go",
		Limit:     10,
	}, &queryRes); err != nil {
		t.Fatalf("worktree.files(query): %v", err)
	}
	if len(queryRes.Files) != 1 || queryRes.Files[0] != "cmd/app/main.go" || queryRes.Truncated {
		t.Fatalf("unexpected query result: %+v", queryRes)
	}

	var limitedRes protocol.ListWorktreeFilesResult
	if err := cli.Call(ctx, protocol.MethodWorktreeFiles, protocol.ListWorktreeFilesParams{
		ProjectID: openRes.ID,
		Limit:     2,
	}, &limitedRes); err != nil {
		t.Fatalf("worktree.files(limit): %v", err)
	}
	if len(limitedRes.Files) != 2 || !limitedRes.Truncated {
		t.Fatalf("expected 2 files with truncated=true, got %+v", limitedRes)
	}

	// 3. Linked worktree resolution strictly via registered Store worktree ID.
	var wt protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeCreate, daemon.WorktreeCreateParams{
		ProjectID: openRes.ID,
		Branch:    "feat/files-test",
		BaseRef:   "main",
	}, &wt); err != nil {
		t.Fatalf("worktree.create: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.Path, "linked_only.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatalf("write linked_only.txt: %v", err)
	}

	var wtFiles protocol.ListWorktreeFilesResult
	if err := cli.Call(ctx, protocol.MethodWorktreeFiles, protocol.ListWorktreeFilesParams{
		WorktreeID: wt.ID,
		Query:      "linked_only",
	}, &wtFiles); err != nil {
		t.Fatalf("worktree.files(worktree): %v", err)
	}
	if wtFiles.WorktreeID != wt.ID || len(wtFiles.Files) != 1 || wtFiles.Files[0] != "linked_only.txt" {
		t.Fatalf("unexpected linked worktree files result: %+v", wtFiles)
	}

	// 4. Error handling: missing params, unknown worktree, unknown project.
	errMissing := cli.Call(ctx, protocol.MethodWorktreeFiles, protocol.ListWorktreeFilesParams{}, nil)
	assertRPCErrorCode(t, errMissing, protocol.ErrInvalidParams)

	errUnknownWT := cli.Call(ctx, protocol.MethodWorktreeFiles, protocol.ListWorktreeFilesParams{
		WorktreeID: "wt_does_not_exist",
	}, nil)
	assertRPCErrorCode(t, errUnknownWT, protocol.ErrWorktreeNotFound)

	errUnknownProj := cli.Call(ctx, protocol.MethodWorktreeFiles, protocol.ListWorktreeFilesParams{
		ProjectID: "proj_does_not_exist",
	}, nil)
	assertRPCErrorCode(t, errUnknownProj, protocol.ErrProjectNotFound)
}

func TestSessionCommandsRPC_LiveObserver_DiscovererCacheSingleflight_AndCommandsUpdated(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repo := initGitRepo(t)

	// Driver 1 (Antigravity): live CommandCatalogObserver with initial commands + dynamic updates.
	liveDrv := newCommandTestDriver(protocol.HarnessAntigravity)
	liveDrv.SetInitialCommands([]protocol.SlashCommand{
		{Name: "init", Description: "Initialize agent context", Source: "agent"},
	})
	liveDrv.SetDiscoverFn(func(_ context.Context, _ string) ([]protocol.SlashCommand, error) {
		return []protocol.SlashCommand{
			{Name: "fallback-discover", Description: "Should not run when observer populated", Source: "skill"},
		}, nil
	})

	// Driver 2 (Codex): CommandDiscoverer without initial live observer commands -> exercises 60s cache + singleflight.
	discGate := make(chan struct{})
	discStarted := make(chan struct{}, 4)
	discDrv := newCommandTestDriver(protocol.HarnessCodex)
	var discVersion atomic.Int32
	discVersion.Store(1)
	discDrv.SetDiscoverFn(func(dctx context.Context, cwd string) ([]protocol.SlashCommand, error) {
		select {
		case discStarted <- struct{}{}:
		default:
		}
		select {
		case <-discGate:
		case <-dctx.Done():
			return nil, dctx.Err()
		}
		v := discVersion.Load()
		return []protocol.SlashCommand{
			{
				Name:        fmt.Sprintf("skill-v%d", v),
				Description: "Discovered in " + filepath.Base(cwd),
				InputHint:   "<arg>",
				Source:      "skill",
			},
		}, nil
	})

	// Driver 3 (OMP): plain driver without CommandDiscoverer or CommandCatalogObserver.
	plainDrv := newMockDriver(protocol.HarnessOMP, false)

	srv, _ := startTestServer(t, daemon.Config{
		HostID:             "host-sess-cmds",
		LoopbackListen:     "127.0.0.1:0",
		Drivers:            []adapter.Driver{liveDrv, discDrv, plainDrv},
		SkipCatalogPrewarm: true,
	})

	// Deterministic clock for 60s TTL verification.
	var clockMu sync.Mutex
	curTime := time.Date(2026, 6, 1, 15, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curTime
	}
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		curTime = curTime.Add(d)
		clockMu.Unlock()
	}
	srv.Orchestrator().SetCommandNowFunc(getNow)

	cli, _ := dialAndHandshake(t, ctx, srv, srv.LocalToken())
	var subRes daemon.SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repo}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	// 1. Validation errors on session.commands.
	assertRPCErrorCode(t, cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{}, nil), protocol.ErrInvalidParams)
	assertRPCErrorCode(t, cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{SessionID: "sess_missing"}, nil), protocol.ErrSessionNotFound)

	// 2. Non-CommandDiscoverer driver returns empty slice without error.
	var plainSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Plain Session",
		Harness:   protocol.HarnessOMP,
	}, &plainSess); err != nil {
		t.Fatalf("session.create(omp): %v", err)
	}
	var plainCmds []protocol.SlashCommand
	if err := cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: plainSess.ID,
	}, &plainCmds); err != nil {
		t.Fatalf("session.commands(omp): %v", err)
	}
	if len(plainCmds) != 0 {
		t.Fatalf("expected empty commands for plain driver, got %+v", plainCmds)
	}

	// 3. Live CommandCatalogObserver: initial DiscoveredCommands harvested immediately + EventCommandsUpdated broadcast.
	var liveSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Live Observer Session",
		Harness:   protocol.HarnessAntigravity,
	}, &liveSess); err != nil {
		t.Fatalf("session.create(antigravity): %v", err)
	}

	var initialCmds []protocol.SlashCommand
	if err := cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: liveSess.ID,
	}, &initialCmds); err != nil {
		t.Fatalf("session.commands(antigravity initial): %v", err)
	}
	if len(initialCmds) != 1 || initialCmds[0].Name != "init" || initialCmds[0].Source != "agent" {
		t.Fatalf("unexpected initial observer commands: %+v", initialCmds)
	}
	if liveDrv.discoverCalls.Load() != 0 {
		t.Fatalf("expected 0 DiscoverCommands calls when live observer already populated commands, got %d", liveDrv.discoverCalls.Load())
	}

	evInit := cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == liveSess.ID && env.Type == protocol.EventCommandsUpdated
	})
	var initPayload protocol.CommandsUpdatedPayload
	if err := json.Unmarshal(evInit.Payload, &initPayload); err != nil {
		t.Fatalf("unmarshal initial EventCommandsUpdated: %v", err)
	}
	if len(initPayload.Commands) != 1 || initPayload.Commands[0].Name != "init" {
		t.Fatalf("unexpected initial EventCommandsUpdated payload: %+v", initPayload)
	}

	// 4. Runtime SetOnCommandsChanged updates sessionCommands and broadcasts EventCommandsUpdated.
	liveHandles := liveDrv.Handles()
	if len(liveHandles) != 1 {
		t.Fatalf("expected 1 live handle, got %d", len(liveHandles))
	}
	liveHandles[0].EmitCommandsChanged([]protocol.SlashCommand{
		{Name: "init", Description: "Initialize agent context", Source: "agent"},
		{Name: "review", Description: "Review current diff", InputHint: "<path>", Source: "agent"},
	})
	evUpdated := cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		if env.SessionID != liveSess.ID || env.Type != protocol.EventCommandsUpdated {
			return false
		}
		var p protocol.CommandsUpdatedPayload
		return json.Unmarshal(env.Payload, &p) == nil && len(p.Commands) == 2
	})
	var updPayload protocol.CommandsUpdatedPayload
	if err := json.Unmarshal(evUpdated.Payload, &updPayload); err != nil {
		t.Fatalf("unmarshal updated EventCommandsUpdated: %v", err)
	}
	if updPayload.Commands[1].Name != "review" || updPayload.Commands[1].InputHint != "<path>" {
		t.Fatalf("unexpected updated EventCommandsUpdated payload: %+v", updPayload)
	}

	var afterUpdateCmds []protocol.SlashCommand
	if err := cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: liveSess.ID,
	}, &afterUpdateCmds); err != nil {
		t.Fatalf("session.commands(antigravity updated): %v", err)
	}
	if len(afterUpdateCmds) != 2 || afterUpdateCmds[1].Name != "review" {
		t.Fatalf("unexpected commands after SetOnCommandsChanged: %+v", afterUpdateCmds)
	}

	// 5. CommandDiscoverer singleflight dedup + 60s TTL cache across multiple sessions in same (harness, cwd).
	var sA, sB protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Discover Session A",
		Harness:   protocol.HarnessCodex,
	}, &sA); err != nil {
		t.Fatalf("session.create(codex A): %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Discover Session B",
		Harness:   protocol.HarnessCodex,
	}, &sB); err != nil {
		t.Fatalf("session.create(codex B): %v", err)
	}

	const concurrentCalls = 5
	results := make([][]protocol.SlashCommand, concurrentCalls)
	errs := make([]error, concurrentCalls)
	var wg sync.WaitGroup
	for i := 0; i < concurrentCalls; i++ {
		wg.Add(1)
		sid := sA.ID
		if i%2 == 1 {
			sid = sB.ID
		}
		go func(idx int, targetSID string) {
			defer wg.Done()
			errs[idx] = cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
				SessionID: targetSID,
			}, &results[idx])
		}(i, sid)
	}

	select {
	case <-discStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for CommandDiscoverer.DiscoverCommands to start")
	}
	// Give sibling RPC goroutines time to hit singleflight wait channel.
	time.Sleep(60 * time.Millisecond)
	if got := discDrv.discoverCalls.Load(); got != 1 {
		t.Fatalf("expected singleflight dedup (1 DiscoverCommands call), got %d", got)
	}

	close(discGate)
	wg.Wait()
	for i := 0; i < concurrentCalls; i++ {
		if errs[i] != nil {
			t.Fatalf("concurrent caller %d failed: %v", i, errs[i])
		}
		if len(results[i]) != 1 || results[i][0].Name != "skill-v1" {
			t.Fatalf("concurrent caller %d got unexpected commands: %+v", i, results[i])
		}
	}
	if got := discDrv.discoverCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 DiscoverCommands call after fan-in, got %d", got)
	}

	// Within 60s TTL -> cached hit, zero extra CLI discovery calls.
	advanceClock(30 * time.Second)
	var cachedCmds []protocol.SlashCommand
	if err := cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: sA.ID,
	}, &cachedCmds); err != nil {
		t.Fatalf("session.commands(cached): %v", err)
	}
	if len(cachedCmds) != 1 || cachedCmds[0].Name != "skill-v1" || discDrv.discoverCalls.Load() != 1 {
		t.Fatalf("expected 60s cache hit (calls=%d), got %+v", discDrv.discoverCalls.Load(), cachedCmds)
	}

	// Past 60s TTL -> expires and re-discovers v2.
	discVersion.Store(2)
	advanceClock(35 * time.Second)
	var refreshedCmds []protocol.SlashCommand
	if err := cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: sA.ID,
	}, &refreshedCmds); err != nil {
		t.Fatalf("session.commands(post-TTL): %v", err)
	}
	if len(refreshedCmds) != 1 || refreshedCmds[0].Name != "skill-v2" || discDrv.discoverCalls.Load() != 2 {
		t.Fatalf("expected post-TTL refresh to skill-v2 (calls=%d), got %+v", discDrv.discoverCalls.Load(), refreshedCmds)
	}

	// 6. SetHarness clears old live sessionCommands and ignores stale callbacks from the closed handle.
	var switched protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionSetHarness, protocol.SetSessionHarnessParams{
		SessionID: liveSess.ID,
		Harness:   protocol.HarnessCodex,
	}, &switched); err != nil {
		t.Fatalf("session.set_harness: %v", err)
	}
	// Stale callback from old Antigravity handle must NOT overwrite switched session commands!
	liveHandles[0].EmitCommandsChanged([]protocol.SlashCommand{
		{Name: "stale-old-harness", Source: "agent"},
	})
	var switchedCmds []protocol.SlashCommand
	if err := cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: liveSess.ID,
	}, &switchedCmds); err != nil {
		t.Fatalf("session.commands(after set_harness): %v", err)
	}
	if len(switchedCmds) != 1 || switchedCmds[0].Name != "skill-v2" {
		t.Fatalf("expected switched session to serve Codex commands (not stale Antigravity), got %+v", switchedCmds)
	}

	// 7. MoveWorktree clears sessionCommands and discovers for the new worktree cwd.
	var moved protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionMoveWorktree, protocol.MoveSessionWorktreeParams{
		SessionID:      liveSess.ID,
		CreateWorktree: true,
		Branch:         "feat/cmd-wt",
		BaseBranch:     "main",
	}, &moved); err != nil {
		t.Fatalf("session.move_worktree: %v", err)
	}
	var movedCmds []protocol.SlashCommand
	if err := cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: liveSess.ID,
	}, &movedCmds); err != nil {
		t.Fatalf("session.commands(after move_worktree): %v", err)
	}
	if len(movedCmds) != 1 || discDrv.discoverCalls.Load() != 3 {
		t.Fatalf("expected fresh discovery in moved worktree (calls=%d), got %+v", discDrv.discoverCalls.Load(), movedCmds)
	}

	// 8. Lazy session resumption (ensureLiveSession) re-attaches CommandCatalogObserver after CloseSession.
	liveDrv.SetInitialCommands([]protocol.SlashCommand{
		{Name: "resumed-cmd", Description: "Harvested on lazy resume", Source: "agent"},
	})
	var resumeSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Resume Observer Session",
		Harness:   protocol.HarnessAntigravity,
	}, &resumeSess); err != nil {
		t.Fatalf("session.create(resume): %v", err)
	}
	if err := srv.Orchestrator().CloseSession(resumeSess.ID); err != nil {
		t.Fatalf("CloseSession: %v", err)
	}
	liveDrv.SetInitialCommands([]protocol.SlashCommand{
		{Name: "resumed-v2", Description: "Harvested after restart", Source: "agent"},
	})
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: resumeSess.ID,
			Prompt:    "wake session",
		},
	}, nil); err != nil {
		t.Fatalf("turn.start(resume): %v", err)
	}
	cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		if env.SessionID != resumeSess.ID || env.Type != protocol.EventCommandsUpdated {
			return false
		}
		var p protocol.CommandsUpdatedPayload
		return json.Unmarshal(env.Payload, &p) == nil && len(p.Commands) == 1 && p.Commands[0].Name == "resumed-v2"
	})
	var resumedCmds []protocol.SlashCommand
	if err := cli.Call(ctx, protocol.MethodSessionCommands, protocol.ListSessionCommandsParams{
		SessionID: resumeSess.ID,
	}, &resumedCmds); err != nil {
		t.Fatalf("session.commands(resumed): %v", err)
	}
	if len(resumedCmds) != 1 || resumedCmds[0].Name != "resumed-v2" {
		t.Fatalf("expected resumed observer commands, got %+v", resumedCmds)
	}
}

func TestDaemonNonSteerableQueueAutoDrainAnnotationsAndDispatchError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := &controlledDriver{kind: protocol.HarnessAntigravity, canSteer: false, blocking: true}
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
		Title:     "Non-Steerable ACP Queue Session",
		Harness:   protocol.HarnessAntigravity,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	if sess.Capabilities.CanSteer {
		t.Fatalf("expected CanSteer=false for non-steerable harness, got %+v", sess.Capabilities)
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

	// 1. Start initial active turn on CanSteer == false session.
	if err := cli.Call(ctx, protocol.MethodTurnStart, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "turn-1",
	}, nil); err != nil {
		t.Fatalf("turn.start: %v", err)
	}
	select {
	case p := <-h.turnStartedCh:
		if p != "turn-1" {
			t.Fatalf("expected turn-1 started, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for turn-1 to start")
	}

	// 2. Direct turn.steer remains strictly rejected when CanSteer == false.
	var steerErr *protocol.RPCError
	err := cli.Call(ctx, protocol.MethodTurnSteer, protocol.SteerTurnParams{
		SessionID:   sess.ID,
		Instruction: "should fail steer",
	}, nil)
	if !errors.As(err, &steerErr) || steerErr.ErrorCode != protocol.ErrCapabilityUnsupported {
		t.Fatalf("expected ErrCapabilityUnsupported on turn.steer for CanSteer=false, got %v", err)
	}

	// 3. Queue two follow-up prompts while turn-1 is running.
	var q1, q2 protocol.QueueTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
		SessionID: sess.ID,
		Prompt:    "followup-1",
	}, &q1); err != nil {
		t.Fatalf("turn.queue followup-1: %v", err)
	}
	if q1.QueueID == "" || q1.Position != 1 {
		t.Fatalf("unexpected q1 result: %+v", q1)
	}
	if err := cli.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
		SessionID: sess.ID,
		Prompt:    "followup-2",
	}, &q2); err != nil {
		t.Fatalf("turn.queue followup-2: %v", err)
	}
	if q2.QueueID == "" || q2.Position != 2 {
		t.Fatalf("unexpected q2 result: %+v", q2)
	}

	// 4. SubmitAnnotations while running on CanSteer == false queues instead of ErrSessionBusy.
	var annRes daemon.SubmitAnnotationsRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnSubmitAnnotations, daemon.SubmitAnnotationsRPCParams{
		SubmitAnnotationsParams: protocol.SubmitAnnotationsParams{
			SessionID: sess.ID,
			Prompt:    "Please fix review note",
			Annotations: []protocol.InlineAnnotation{
				{
					ID:       "ann-1",
					FilePath: "internal/daemon/orchestrator.go",
					Side:     "new",
					Line:     42,
					Comment:  "Preserve diff_annotation attachment",
				},
			},
		},
	}, &annRes); err != nil {
		t.Fatalf("turn.submit_annotations on running CanSteer=false session failed: %v", err)
	}
	if annRes.Mode != "queued" || annRes.TurnID == "" || annRes.SessionID != sess.ID {
		t.Fatalf("expected queued SubmitAnnotationsRPCResult, got %+v", annRes)
	}

	// 5. Complete turns one by one and verify FIFO auto-dispatch of followup-1, followup-2, and annotations.
	h.releaseCh <- "end_turn"
	select {
	case p := <-h.turnStartedCh:
		if p != "followup-1" {
			t.Fatalf("expected followup-1 auto-dispatched next, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for followup-1 auto-dispatch")
	}

	h.releaseCh <- "end_turn"
	select {
	case p := <-h.turnStartedCh:
		if p != "followup-2" {
			t.Fatalf("expected followup-2 auto-dispatched next, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for followup-2 auto-dispatch")
	}

	h.releaseCh <- "end_turn"
	var annDispatchedPrompt string
	select {
	case p := <-h.turnStartedCh:
		annDispatchedPrompt = p
		if !strings.Contains(p, "Preserve diff_annotation attachment") || !strings.Contains(p, "Please fix review note") {
			t.Fatalf("expected queued annotations prompt auto-dispatched, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for queued annotations auto-dispatch")
	}

	atts := h.Attachments()
	if len(atts) != 4 || len(atts[3]) != 1 ||
		atts[3][0].Kind != "diff_annotation" ||
		atts[3][0].Path != "internal/daemon/orchestrator.go" ||
		atts[3][0].StartLine != 42 ||
		atts[3][0].Content != "Preserve diff_annotation attachment" {
		t.Fatalf("expected diff_annotation attachment preserved on queued annotations turn, got %+v", atts)
	}

	gotPrompts := h.Prompts()
	wantPrompts := []string{"turn-1", "followup-1", "followup-2", annDispatchedPrompt}
	if !slices.Equal(gotPrompts, wantPrompts) {
		t.Fatalf("executed prompt order = %v, want %v", gotPrompts, wantPrompts)
	}

	// 6. Verify failed queued auto-dispatch emits EventSessionError instead of being swallowed.
	var qFail protocol.QueueTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
		SessionID: sess.ID,
		Prompt:    "fail-on-dispatch",
	}, &qFail); err != nil {
		t.Fatalf("turn.queue fail-on-dispatch: %v", err)
	}
	h.SetFailNextStartErr(errors.New("simulated auto-dispatch failure"))
	h.releaseCh <- "end_turn"

	errEv := cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sess.ID && env.Type == protocol.EventSessionError
	})
	var errPayload protocol.SessionErrorPayload
	if err := json.Unmarshal(errEv.Payload, &errPayload); err != nil {
		t.Fatalf("unmarshal EventSessionError: %v", err)
	}
	if !errPayload.Recoverable || !strings.Contains(errPayload.Error.Message, "simulated auto-dispatch failure") {
		t.Fatalf("unexpected EventSessionError payload: %+v", errPayload)
	}
}

func TestDaemonZeroConfigAutoWSSPairingAndRebootPersistence(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-zero-config")
	startInstance := func() (*daemon.Server, context.CancelFunc) {
		t.Helper()
		srvCtx, srvCancel := context.WithCancel(context.Background())
		srv, err := daemon.NewServer(srvCtx, daemon.Config{
			HomeDir:            homeDir,
			HostID:             "host-auto-wss",
			HostName:           "devbox",
			LoopbackListen:     "127.0.0.1:0",
			WSSListen:          "",
			RelayURL:           "",
			SkipCatalogPrewarm: true,
		})
		if err != nil {
			srvCancel()
			t.Fatalf("NewServer: %v", err)
		}
		if err := srv.Start(srvCtx); err != nil {
			srvCancel()
			t.Fatalf("Server.Start: %v", err)
		}
		t.Cleanup(func() {
			srvCancel()
			shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer shCancel()
			_ = srv.Shutdown(shCtx)
		})
		return srv, srvCancel
	}
	stopInstance := func(srv *daemon.Server, srvCancel context.CancelFunc) {
		t.Helper()
		srvCancel()
		shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shCancel()
		if err := srv.Shutdown(shCtx); err != nil {
			t.Fatalf("Server.Shutdown: %v", err)
		}
	}

	// 1. Cold boot with 0 paired devices: no LAN/WSS port should be opened yet.
	srv1, cancel1 := startInstance()
	if got := srv1.WSSAddr(); got != "" {
		t.Fatalf("expected WSSAddr empty with 0 paired devices, got %q", got)
	}
	if got := srv1.WSSURL(); got != "" {
		t.Fatalf("expected WSSURL empty with 0 paired devices, got %q", got)
	}

	// 2. Requesting a pairing invite over local loopback hot-starts TLS 1.3 WSS on demand.
	localCli1 := dialLocalRPC(t, ctx, srv1, srv1.LocalToken())
	var bundle protocol.PairingBundle
	if err := localCli1.Call(ctx, daemon.MethodAuthPairInvite, nil, &bundle); err != nil {
		t.Fatalf("auth.pair_invite: %v", err)
	}
	wssAddr1 := srv1.WSSAddr()
	if wssAddr1 == "" {
		t.Fatal("expected WSS listener to hot-start after auth.pair_invite")
	}
	_, port1, err := net.SplitHostPort(wssAddr1)
	if err != nil || port1 == "" {
		t.Fatalf("SplitHostPort(%q): port=%q err=%v", wssAddr1, port1, err)
	}
	if !strings.HasPrefix(bundle.WSSURL, "wss://") ||
		strings.Contains(bundle.WSSURL, "0.0.0.0") ||
		strings.Contains(bundle.WSSURL, "[::]") {
		t.Fatalf("expected reachable advertised WSSURL without wildcard host, got %q", bundle.WSSURL)
	}
	if !strings.HasPrefix(bundle.CertFingerprintSHA256, "sha256:") || !strings.HasPrefix(bundle.OneTimeCode, "SKN-") {
		t.Fatalf("unexpected PairingBundle metadata: %+v", bundle)
	}
	persistedPortRaw, err := os.ReadFile(filepath.Join(homeDir, "wss_port"))
	if err != nil {
		t.Fatalf("expected persisted wss_port state file: %v", err)
	}
	if strings.TrimSpace(string(persistedPortRaw)) != port1 {
		t.Fatalf("persisted wss_port = %q, want %q", strings.TrimSpace(string(persistedPortRaw)), port1)
	}

	// 3. Pair via pinned TLS 1.3 WSS on the advertised URL, then handshake + ping.
	wssDialer := transport.NewWSSDialer()
	wssStream1, err := wssDialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "host-auto-wss",
		PrimaryMode:           protocol.TransportWSS,
		Address:               bundle.WSSURL,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	})
	if err != nil {
		t.Fatalf("WSSDialer.Dial(%q): %v", bundle.WSSURL, err)
	}
	wssCli1 := newTestRPCClient(wssStream1)

	var pairResp protocol.PairExchangeResponse
	if err := wssCli1.Call(ctx, protocol.MethodAuthPair, protocol.PairExchangeRequest{
		ClientName:            "pixel-9",
		ClientPlatform:        "android",
		OneTimeCode:           bundle.OneTimeCode,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	}, &pairResp); err != nil {
		_ = wssCli1.Close()
		t.Fatalf("auth.pair over auto-started WSS: %v", err)
	}
	if pairResp.AccessToken == "" {
		_ = wssCli1.Close()
		t.Fatalf("expected non-empty AccessToken in PairExchangeResponse: %+v", pairResp)
	}

	var hs1 protocol.AuthHandshakeResponse
	if err := wssCli1.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         pairResp.AccessToken,
		ClientName:    "pixel-9",
		ClientVersion: "1.0.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hs1); err != nil {
		_ = wssCli1.Close()
		t.Fatalf("auth.handshake over auto-started WSS: %v", err)
	}

	var ping1 map[string]any
	if err := wssCli1.Call(ctx, protocol.MethodDaemonPing, nil, &ping1); err != nil {
		_ = wssCli1.Close()
		t.Fatalf("daemon.ping over auto-started WSS: %v", err)
	}
	if pong, _ := ping1["pong"].(bool); !pong {
		_ = wssCli1.Close()
		t.Fatalf("expected pong=true, got %+v", ping1)
	}
	_ = wssCli1.Close()
	_ = localCli1.Close()
	stopInstance(srv1, cancel1)

	// 4. Reboot simulation with zero config (WSSListen==""): WSS must auto-start on the
	// exact same port and TLS fingerprint, allowing immediate reconnect without re-pairing.
	srv2, cancel2 := startInstance()
	wssAddr2 := srv2.WSSAddr()
	if wssAddr2 == "" {
		t.Fatal("expected WSS listener to auto-start on reboot when active paired devices exist")
	}
	_, port2, err := net.SplitHostPort(wssAddr2)
	if err != nil || port2 != port1 {
		t.Fatalf("reboot WSS port = %q (addr=%q, err=%v), want %q", port2, wssAddr2, err, port1)
	}
	if gotFP := srv2.CertFingerprintSHA256(); gotFP != bundle.CertFingerprintSHA256 {
		t.Fatalf("reboot CertFingerprintSHA256 = %q, want %q", gotFP, bundle.CertFingerprintSHA256)
	}

	wssStream2, err := wssDialer.Dial(ctx, transport.EndpointConfig{
		HostID:                "host-auto-wss",
		PrimaryMode:           protocol.TransportWSS,
		Address:               bundle.WSSURL,
		CertFingerprintSHA256: bundle.CertFingerprintSHA256,
	})
	if err != nil {
		t.Fatalf("WSSDialer.Dial after reboot(%q): %v", bundle.WSSURL, err)
	}
	wssCli2 := newTestRPCClient(wssStream2)

	var hs2 protocol.AuthHandshakeResponse
	if err := wssCli2.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         pairResp.AccessToken,
		ClientName:    "pixel-9",
		ClientVersion: "1.0.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hs2); err != nil {
		_ = wssCli2.Close()
		t.Fatalf("auth.handshake after reboot without re-pairing: %v", err)
	}
	var ping2 map[string]any
	if err := wssCli2.Call(ctx, protocol.MethodDaemonPing, nil, &ping2); err != nil {
		_ = wssCli2.Close()
		t.Fatalf("daemon.ping after reboot: %v", err)
	}
	if pong, _ := ping2["pong"].(bool); !pong {
		_ = wssCli2.Close()
		t.Fatalf("expected pong=true after reboot, got %+v", ping2)
	}
	_ = wssCli2.Close()

	// 5. Revoke all paired clients, reboot again -> daemon must return to loopback-only mode.
	localCli2 := dialLocalRPC(t, ctx, srv2, srv2.LocalToken())
	var paired []pairmodel.PairedClient
	if err := localCli2.Call(ctx, daemon.MethodAuthPairedList, nil, &paired); err != nil {
		t.Fatalf("auth.paired_list: %v", err)
	}
	if len(paired) != 1 || paired[0].Revoked {
		t.Fatalf("expected 1 active paired client, got %+v", paired)
	}
	if err := localCli2.Call(ctx, daemon.MethodAuthPairedRevoke, daemon.PairedRevokeParams{
		ClientID: paired[0].ID,
	}, nil); err != nil {
		t.Fatalf("auth.paired_revoke: %v", err)
	}
	_ = localCli2.Close()
	stopInstance(srv2, cancel2)

	srv3, cancel3 := startInstance()
	if got := srv3.WSSAddr(); got != "" {
		t.Fatalf("expected WSSAddr empty after revoking all paired devices and rebooting, got %q", got)
	}
	if got := srv3.WSSURL(); got != "" {
		t.Fatalf("expected WSSURL empty after revoking all paired devices and rebooting, got %q", got)
	}
	stopInstance(srv3, cancel3)
}

func TestDaemonWSSWildcardAdvertiseAndPublicURLOverride(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	const wantPublicURL = "wss://home.example.com:49280/ws"
	srv, _ := startTestServer(t, daemon.Config{
		HostID:             "host-ddns",
		HostName:           "home-server",
		WSSListen:          "0.0.0.0:0",
		WSSPublicURL:       wantPublicURL,
		SkipCatalogPrewarm: true,
	})

	if got := srv.WSSURL(); got != wantPublicURL {
		t.Fatalf("Server.WSSURL() = %q, want %q", got, wantPublicURL)
	}

	localCli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	var bundle protocol.PairingBundle
	if err := localCli.Call(ctx, daemon.MethodAuthPairInvite, nil, &bundle); err != nil {
		t.Fatalf("auth.pair_invite: %v", err)
	}
	if bundle.WSSURL != wantPublicURL {
		t.Fatalf("PairingBundle.WSSURL = %q, want %q", bundle.WSSURL, wantPublicURL)
	}
	if !strings.HasPrefix(bundle.CertFingerprintSHA256, "sha256:") || !strings.HasPrefix(bundle.OneTimeCode, "SKN-") {
		t.Fatalf("unexpected PairingBundle metadata: %+v", bundle)
	}
}

func TestOrchestratorTurnSendAtomicConcurrentSteerAndInterruptPromote(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Part A: Steerable session — two rapid concurrent steers via turn.send must NEVER
	// overwrite each other or abort the active turn, and delivery="steer" on idle starts cleanly.
	steerableDrv := &controlledDriver{kind: protocol.HarnessCodex, canSteer: true, blocking: true}
	noSteerDrv := &controlledDriver{kind: protocol.HarnessOpenCode, canSteer: false, blocking: true}
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{steerableDrv, noSteerDrv},
		SkipCatalogPrewarm: true,
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repoDir := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repoDir}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var steerSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Steerable Atomic Send",
		Harness:   protocol.HarnessCodex,
	}, &steerSess); err != nil {
		t.Fatalf("session.create steerSess: %v", err)
	}

	// 1. Sending with delivery="steer" while IDLE starts cleanly instead of failing with conflict.
	var idleRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID:   steerSess.ID,
		Prompt:      "turn-1",
		Delivery:    protocol.SendDeliverySteer,
		ClientMsgID: "cmsg-idle-1",
	}, &idleRes); err != nil {
		t.Fatalf("turn.send idle steer: %v", err)
	}
	if idleRes.Action != "started" || idleRes.TurnID == "" || idleRes.ClientMsgID != "cmsg-idle-1" {
		t.Fatalf("unexpected idle turn.send result: %+v", idleRes)
	}
	hSteer := steerableDrv.HandleForSession(steerSess.ID)
	if hSteer == nil {
		t.Fatal("expected controlledHandle for steerSess")
	}
	<-hSteer.turnStartedCh

	// 2. Two rapid concurrent steers must BOTH succeed and keep the active turn alive!
	errCh := make(chan error, 2)
	resCh := make(chan protocol.SendTurnResult, 2)
	for _, msg := range []string{"interject-1", "interject-2"} {
		msg := msg
		go func() {
			var r protocol.SendTurnResult
			err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
				SessionID:   steerSess.ID,
				Prompt:      msg,
				Delivery:    protocol.SendDeliverySteer,
				ClientMsgID: "cmsg-" + msg,
			}, &r)
			errCh <- err
			resCh <- r
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-errCh; err != nil {
			t.Fatalf("concurrent turn.send steer[%d] failed: %v", i, err)
		}
		r := <-resCh
		if r.Action != "steered" {
			t.Fatalf("expected action=steered for concurrent steer[%d], got %+v", i, r)
		}
	}
	if !srv.Orchestrator().IsSessionRunning(steerSess.ID) {
		t.Fatal("expected active turn to remain running after concurrent steers")
	}
	hSteer.releaseCh <- "end_turn"

	// Part B: Non-steerable session — delivery="interrupt" & turn.promote(interrupt=true)
	// cancel the active turn and automatically dispatch the interrupting prompt on stop_reason="cancelled"!
	var noSteerSess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Interrupt-And-Send Session",
		Harness:   protocol.HarnessOpenCode,
	}, &noSteerSess); err != nil {
		t.Fatalf("session.create noSteerSess: %v", err)
	}

	var startRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: noSteerSess.ID,
		Prompt:    "long-running-turn",
		Delivery:  protocol.SendDeliveryAuto,
	}, &startRes); err != nil {
		t.Fatalf("turn.send start noSteerSess: %v", err)
	}
	hNoSteer := noSteerDrv.HandleForSession(noSteerSess.ID)
	if hNoSteer == nil {
		t.Fatal("expected controlledHandle for noSteerSess")
	}
	if p := <-hNoSteer.turnStartedCh; p != "long-running-turn" {
		t.Fatalf("unexpected initial prompt: %q", p)
	}

	// Queue a normal follow-up first, then send an interrupt-and-send message!
	var normQ protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: noSteerSess.ID,
		Prompt:    "normal-followup",
		Delivery:  protocol.SendDeliveryAuto,
	}, &normQ); err != nil {
		t.Fatalf("turn.send normal queue: %v", err)
	}
	if normQ.Action != "queued" || normQ.Position != 1 {
		t.Fatalf("expected queued pos=1, got %+v", normQ)
	}

	var intrRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID:   noSteerSess.ID,
		Prompt:      "urgent-interrupt-prompt",
		Delivery:    protocol.SendDeliveryInterrupt,
		ClientMsgID: "cmsg-urgent",
	}, &intrRes); err != nil {
		t.Fatalf("turn.send interrupt: %v", err)
	}
	if intrRes.Action != "interrupt_queued" || intrRes.Position != 1 {
		t.Fatalf("expected interrupt_queued pos=1, got %+v", intrRes)
	}

	// Release active turn as "cancelled" — urgent-interrupt-prompt MUST auto-dispatch ahead of normal-followup!
	hNoSteer.releaseCh <- "cancelled"
	select {
	case p := <-hNoSteer.turnStartedCh:
		if p != "urgent-interrupt-prompt" {
			t.Fatalf("expected urgent-interrupt-prompt auto-dispatched after cancel, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for interrupt-and-send prompt dispatch after cancelled turn")
	}

	// Now promote normal-followup with interrupt=true while urgent-interrupt-prompt is running!
	var promoRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnPromote, protocol.PromoteQueuedTurnParams{
		SessionID: noSteerSess.ID,
		QueueID:   normQ.QueueID,
		Interrupt: true,
	}, &promoRes); err != nil {
		t.Fatalf("turn.promote interrupt: %v", err)
	}
	if promoRes.Action != "interrupt_queued" || promoRes.Position != 1 {
		t.Fatalf("expected interrupt_queued from turn.promote, got %+v", promoRes)
	}
	hNoSteer.releaseCh <- "cancelled"
	select {
	case p := <-hNoSteer.turnStartedCh:
		if p != "normal-followup" {
			t.Fatalf("expected promoted normal-followup auto-dispatched after cancel, got %q", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for promoted interrupt prompt dispatch")
	}
	hNoSteer.releaseCh <- "end_turn"
}

func TestRemoteWSSReceivesDaemonHeartbeat(t *testing.T) {
	restore := daemon.SetDaemonHeartbeatIntervalForTest(25 * time.Millisecond)
	defer restore()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	homeDir := t.TempDir()
	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            homeDir,
		WSSListen:          "127.0.0.1:0",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{newMockDriver(protocol.HarnessCodex, false)},
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Server.Start failed: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	// Remote WSS connection must receive daemon.heartbeat once authenticated.
	wssStream, err := transport.NewWSSDialer().Dial(ctx, transport.EndpointConfig{
		Address:               "wss://" + srv.WSSAddr() + "/ws",
		Token:                 srv.LocalToken(),
		CertFingerprintSHA256: srv.CertFingerprintSHA256(),
	})
	if err != nil {
		t.Fatalf("WSSDialer.Dial failed: %v", err)
	}
	wssClient := newTestRPCClient(wssStream)
	defer wssClient.Close()

	for i := 0; i < 2; i++ {
		select {
		case ts := <-wssClient.heartbeatCh:
			if ts.IsZero() {
				t.Fatalf("heartbeat #%d had zero timestamp", i+1)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for remote WSS daemon.heartbeat #%d", i+1)
		}
	}

	// Local loopback connection should NOT emit daemon.heartbeat.
	localStream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		Address: srv.LoopbackWSURL(),
		Token:   srv.LocalToken(),
	})
	if err != nil {
		t.Fatalf("LocalDialer.Dial failed: %v", err)
	}
	localClient := newTestRPCClient(localStream)
	defer localClient.Close()

	select {
	case ts := <-localClient.heartbeatCh:
		t.Fatalf("unexpected daemon.heartbeat on local loopback connection: %v", ts)
	case <-time.After(100 * time.Millisecond):
	}
}

type failingWriteStream struct {
	mode       protocol.TransportMode
	readCh     chan []byte
	failPush   atomic.Bool
	writeCount atomic.Int32
	subAckCh   chan struct{}
	closedCh   chan struct{}
	closeOnce  sync.Once
}

func newFailingWriteStream(mode protocol.TransportMode) *failingWriteStream {
	return &failingWriteStream{
		mode:     mode,
		readCh:   make(chan []byte, 4),
		subAckCh: make(chan struct{}),
		closedCh: make(chan struct{}),
	}
}

func (s *failingWriteStream) Mode() protocol.TransportMode { return s.mode }

func (s *failingWriteStream) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case frame := <-s.readCh:
		return frame, nil
	case <-s.closedCh:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *failingWriteStream) WriteFrame(_ context.Context, _ []byte) error {
	if s.writeCount.Add(1) == 1 {
		close(s.subAckCh)
		return nil
	}
	if s.failPush.Load() {
		return errors.New("injected write failure")
	}
	return nil
}

func (s *failingWriteStream) Close() error {
	s.closeOnce.Do(func() {
		close(s.closedCh)
	})
	return nil
}

func TestSubscribeEventsWriteFailureClosesStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            t.TempDir(),
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{newMockDriver(protocol.HarnessCodex, false)},
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Server.Start failed: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	stream := newFailingWriteStream(protocol.TransportLocal)
	stream.failPush.Store(true)

	subReq, err := protocol.NewRequest(protocol.IntID(1), protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{})
	if err != nil {
		t.Fatalf("NewRequest failed: %v", err)
	}
	rawReq, err := json.Marshal(subReq)
	if err != nil {
		t.Fatalf("Marshal subscribe request failed: %v", err)
	}
	stream.readCh <- rawReq

	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		srv.ServeRPCStreamForTest(ctx, stream)
	}()

	// Wait for events.subscribe RPC response before publishing a live event.
	select {
	case <-stream.subAckCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for events.subscribe response")
	}

	srv.EventHub().Publish(protocol.EventEnvelope{
		Seq:       1,
		SessionID: "sess_write_fail",
		Type:      protocol.EventMessageDelta,
		Timestamp: time.Now().UTC(),
	})

	select {
	case <-stream.closedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected subscribeEvents write failure to close stream promptly")
	}

	select {
	case <-serveDone:
	case <-time.After(2 * time.Second):
		t.Fatal("expected serveRPCStream to exit after subscribeEvents closed stream")
	}
}

func TestSubscribeEventsDeliversOutOfOrderLiveEventsAboveFloor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	// Seed a project, two sessions, and 5 persisted events (seq 1..5).
	st := srv.Store()
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj_ooo",
		HostID:        "local",
		Name:          "ooo-live",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sessA := protocol.Session{
		ID:         "sess_ooo_a",
		ProjectID:  "proj_ooo",
		HostID:     "local",
		Title:      "OOO A",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
	}
	sessB := sessA
	sessB.ID = "sess_ooo_b"
	sessB.Title = "OOO B"
	if err := st.CreateSession(ctx, sessA); err != nil {
		t.Fatalf("CreateSession A: %v", err)
	}
	if err := st.CreateSession(ctx, sessB); err != nil {
		t.Fatalf("CreateSession B: %v", err)
	}

	var seeded []protocol.EventEnvelope
	for i := 1; i <= 5; i++ {
		sid := sessA.ID
		if i%2 == 0 {
			sid = sessB.ID
		}
		ev, err := st.AppendEvent(ctx, sid, "turn_seed", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: fmt.Sprintf("m_%d", i),
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("seed-%d", i),
		})
		if err != nil {
			t.Fatalf("AppendEvent seed %d: %v", i, err)
		}
		seeded = append(seeded, ev)
	}
	afterSeq := seeded[1].Seq  // seq=2
	liveFloor := seeded[4].Seq // seq=5

	// Subscribe with AfterSeq=2 so backlog catches up (2, 5] and sets liveFloor=5.
	var subRes daemon.SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		AfterSeq: afterSeq,
	}, &subRes); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}
	if !subRes.Subscribed || subRes.CurrentSeq != liveFloor {
		t.Fatalf("unexpected subscribe result: %+v (want current_seq=%d)", subRes, liveFloor)
	}

	// Publish duplicates <= liveFloor (must be suppressed), followed by out-of-order live
	// events > liveFloor: seq=N+1 (liveFloor+2) BEFORE seq=N (liveFloor+1), then sentinel liveFloor+3.
	hub := srv.EventHub()
	now := time.Now().UTC()
	hub.Publish(protocol.EventEnvelope{
		Seq:       afterSeq,
		SessionID: sessA.ID,
		Type:      protocol.EventMessageDelta,
		Timestamp: now,
		Payload:   json.RawMessage(`{"delta":"dup-after"}`),
	})
	hub.Publish(protocol.EventEnvelope{
		Seq:       liveFloor,
		SessionID: sessA.ID,
		Type:      protocol.EventMessageDelta,
		Timestamp: now,
		Payload:   json.RawMessage(`{"delta":"dup-floor"}`),
	})
	seqN := liveFloor + 1
	seqNPlus1 := liveFloor + 2
	seqSentinel := liveFloor + 3

	hub.Publish(protocol.EventEnvelope{
		Seq:       seqNPlus1,
		SessionID: sessB.ID,
		Type:      protocol.EventToolCallUpdated,
		Timestamp: now,
		Payload:   json.RawMessage(`{"tool_call_id":"tc_b","status":"done"}`),
	})

	var receivedSeqs []uint64
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case env := <-cli.eventsCh:
			receivedSeqs = append(receivedSeqs, env.Seq)
			if env.Seq == seqNPlus1 {
				goto PublishPhase1LateSeqN
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for seqNPlus1=%d; received=%v", seqNPlus1, receivedSeqs)
		}
	}

PublishPhase1LateSeqN:
	// Publish seq=N AFTER seq=N+1 has already been delivered and advanced lastSentSeq,
	// proving live events > liveFloor arriving out of order across batches are never dropped.
	hub.Publish(protocol.EventEnvelope{
		Seq:       seqN,
		SessionID: sessA.ID,
		Type:      protocol.EventToolCallUpdated,
		Timestamp: now,
		Payload:   json.RawMessage(`{"tool_call_id":"tc_a","status":"done"}`),
	})
	hub.Publish(protocol.EventEnvelope{
		Seq:       seqSentinel,
		SessionID: sessA.ID,
		Type:      protocol.EventTurnCompleted,
		Timestamp: now,
		Payload:   json.RawMessage(`{"turn_id":"t_end","stop_reason":"end_turn"}`),
	})

	for {
		select {
		case env := <-cli.eventsCh:
			receivedSeqs = append(receivedSeqs, env.Seq)
			if env.Seq == seqSentinel {
				goto VerifyPhase1
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for sentinel seq=%d; received=%v", seqSentinel, receivedSeqs)
		}
	}

VerifyPhase1:
	wantPhase1 := []uint64{seeded[2].Seq, seeded[3].Seq, seeded[4].Seq, seqNPlus1, seqN, seqSentinel}
	if !slices.Equal(receivedSeqs, wantPhase1) {
		t.Fatalf("phase 1 delivered seqs = %v, want %v", receivedSeqs, wantPhase1)
	}

	// Re-subscribe on the same connection: prior lastSentSeq (seqSentinel) must advance
	// both backlogCutoff and liveFloor so <= seqSentinel is suppressed while out-of-order
	// events > seqSentinel are both delivered.
	var resubRes daemon.SubscribeEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		AfterSeq: afterSeq,
	}, &resubRes); err != nil {
		t.Fatalf("second events.subscribe: %v", err)
	}

	hub.Publish(protocol.EventEnvelope{
		Seq:       seqSentinel,
		SessionID: sessA.ID,
		Type:      protocol.EventMessageDelta,
		Timestamp: now,
		Payload:   json.RawMessage(`{"delta":"dup-resub-floor"}`),
	})
	seqM := seqSentinel + 1
	seqMPlus1 := seqSentinel + 2
	seqSentinel2 := seqSentinel + 3
	hub.Publish(protocol.EventEnvelope{
		Seq:       seqMPlus1,
		SessionID: sessB.ID,
		Type:      protocol.EventMessageDelta,
		Timestamp: now,
		Payload:   json.RawMessage(`{"delta":"ooo-m-plus-1"}`),
	})

	var receivedPhase2 []uint64
	timer2 := time.NewTimer(5 * time.Second)
	defer timer2.Stop()
	for {
		select {
		case env := <-cli.eventsCh:
			receivedPhase2 = append(receivedPhase2, env.Seq)
			if env.Seq == seqMPlus1 {
				goto PublishPhase2LateSeqM
			}
		case <-timer2.C:
			t.Fatalf("timed out waiting for seqMPlus1=%d; received=%v", seqMPlus1, receivedPhase2)
		}
	}

PublishPhase2LateSeqM:
	hub.Publish(protocol.EventEnvelope{
		Seq:       seqM,
		SessionID: sessA.ID,
		Type:      protocol.EventMessageDelta,
		Timestamp: now,
		Payload:   json.RawMessage(`{"delta":"ooo-m"}`),
	})
	hub.Publish(protocol.EventEnvelope{
		Seq:       seqSentinel2,
		SessionID: sessA.ID,
		Type:      protocol.EventTurnCompleted,
		Timestamp: now,
		Payload:   json.RawMessage(`{"turn_id":"t_end_2","stop_reason":"end_turn"}`),
	})

	for {
		select {
		case env := <-cli.eventsCh:
			receivedPhase2 = append(receivedPhase2, env.Seq)
			if env.Seq == seqSentinel2 {
				goto VerifyPhase2
			}
		case <-timer2.C:
			t.Fatalf("timed out waiting for phase 2 sentinel seq=%d; received=%v", seqSentinel2, receivedPhase2)
		}
	}

VerifyPhase2:
	wantPhase2 := []uint64{seqMPlus1, seqM, seqSentinel2}
	if !slices.Equal(receivedPhase2, wantPhase2) {
		t.Fatalf("phase 2 delivered seqs = %v, want %v", receivedPhase2, wantPhase2)
	}
}

func TestWorktreeDiffAndListReconcileStaleSessionDiffAfterCommit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: repo,
		Name: "reconcile-diff-repo",
	}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	if len(openRes.Worktrees) != 1 {
		t.Fatalf("expected 1 worktree, got %d", len(openRes.Worktrees))
	}
	wt := openRes.Worktrees[0]

	var sessDiff protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		WorktreeID: wt.ID,
		Title:      "Stale Diff Via worktree.diff",
		Harness:    protocol.HarnessCodex,
	}, &sessDiff); err != nil {
		t.Fatalf("session.create sessDiff: %v", err)
	}

	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	// Seed stale non-zero diff stats on both the session and worktree row while git is clean.
	if _, err := srv.Store().AppendEvent(ctx, sessDiff.ID, "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     wt.ID,
		TotalAdditions: 15726,
		TotalDeletions: 3344,
	}); err != nil {
		t.Fatalf("seed stale session diff: %v", err)
	}
	staleWT := wt
	staleWT.Additions = 15726
	staleWT.Deletions = 3344
	staleWT.ChangedFiles = 42
	staleWT.Dirty = true
	if err := srv.Store().UpsertWorktree(ctx, staleWT); err != nil {
		t.Fatalf("seed stale worktree row: %v", err)
	}

	beforeDiffSess, err := srv.Store().GetSession(ctx, sessDiff.ID)
	if err != nil {
		t.Fatalf("GetSession before worktree.diff: %v", err)
	}
	if beforeDiffSess.Additions != 15726 || beforeDiffSess.Deletions != 3344 {
		t.Fatalf("expected stale counts 15726/3344, got +%d -%d", beforeDiffSess.Additions, beforeDiffSess.Deletions)
	}

	// Ensure wall clock advances past UpdatedAt so preserving updated_at_ms is observable.
	time.Sleep(15 * time.Millisecond)

	var diffRes protocol.DiffUpdatedPayload
	if err := cli.Call(ctx, protocol.MethodWorktreeDiff, daemon.WorktreeDiffParams{
		WorktreeID: wt.ID,
	}, &diffRes); err != nil {
		t.Fatalf("worktree.diff: %v", err)
	}
	if diffRes.TotalAdditions != 0 || diffRes.TotalDeletions != 0 {
		t.Fatalf("expected clean diff 0/0, got +%d -%d", diffRes.TotalAdditions, diffRes.TotalDeletions)
	}

	ev := cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sessDiff.ID && env.Type == protocol.EventDiffUpdated
	})
	var evPayload protocol.DiffUpdatedPayload
	if err := json.Unmarshal(ev.Payload, &evPayload); err != nil {
		t.Fatalf("unmarshal EventDiffUpdated payload: %v", err)
	}
	if evPayload.WorktreeID != wt.ID || evPayload.TotalAdditions != 0 || evPayload.TotalDeletions != 0 {
		t.Fatalf("expected published EventDiffUpdated{wt=%s, 0, 0}, got %+v", wt.ID, evPayload)
	}

	afterDiffSess, err := srv.Store().GetSession(ctx, sessDiff.ID)
	if err != nil {
		t.Fatalf("GetSession after worktree.diff: %v", err)
	}
	if afterDiffSess.Additions != 0 || afterDiffSess.Deletions != 0 {
		t.Fatalf("expected reconciled session counts 0/0, got +%d -%d", afterDiffSess.Additions, afterDiffSess.Deletions)
	}
	if !afterDiffSess.UpdatedAt.Equal(beforeDiffSess.UpdatedAt) {
		t.Fatalf("expected UpdatedAt preserved (%v), got %v", beforeDiffSess.UpdatedAt, afterDiffSess.UpdatedAt)
	}

	syncedWT, err := srv.Store().GetWorktree(ctx, wt.ID)
	if err != nil {
		t.Fatalf("GetWorktree after worktree.diff: %v", err)
	}
	if syncedWT.Additions != 0 || syncedWT.Deletions != 0 || syncedWT.ChangedFiles != 0 || syncedWT.Dirty {
		t.Fatalf("expected synced clean worktree row, got %+v", syncedWT)
	}

	// Second worktree.diff when already in sync should not emit another EventDiffUpdated.
	if err := cli.Call(ctx, protocol.MethodWorktreeDiff, daemon.WorktreeDiffParams{
		WorktreeID: wt.ID,
	}, &diffRes); err != nil {
		t.Fatalf("second worktree.diff: %v", err)
	}
	select {
	case dup := <-cli.eventsCh:
		if dup.SessionID == sessDiff.ID && dup.Type == protocol.EventDiffUpdated {
			t.Fatalf("unexpected duplicate EventDiffUpdated on already-synced session: %+v", dup)
		}
	case <-time.After(100 * time.Millisecond):
	}

	// Separately verify worktree.list reconciles stale non-zero session counts on clean worktrees.
	var sessList protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		WorktreeID: wt.ID,
		Title:      "Stale Diff Via worktree.list",
		Harness:    protocol.HarnessCodex,
	}, &sessList); err != nil {
		t.Fatalf("session.create sessList: %v", err)
	}
	if _, err := srv.Store().AppendEvent(ctx, sessList.ID, "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     wt.ID,
		TotalAdditions: 15726,
		TotalDeletions: 3344,
	}); err != nil {
		t.Fatalf("seed stale sessList diff: %v", err)
	}

	beforeListSess, err := srv.Store().GetSession(ctx, sessList.ID)
	if err != nil {
		t.Fatalf("GetSession before worktree.list: %v", err)
	}
	if beforeListSess.Additions != 15726 || beforeListSess.Deletions != 3344 {
		t.Fatalf("expected stale sessList counts 15726/3344, got +%d -%d", beforeListSess.Additions, beforeListSess.Deletions)
	}

	time.Sleep(15 * time.Millisecond)

	var wtList []protocol.WorktreeInfo
	if err := cli.Call(ctx, protocol.MethodWorktreeList, daemon.ProjectIDParams{
		ProjectID: openRes.ID,
	}, &wtList); err != nil {
		t.Fatalf("worktree.list: %v", err)
	}

	listEv := cli.WaitForEvent(t, 3*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sessList.ID && env.Type == protocol.EventDiffUpdated
	})
	var listEvPayload protocol.DiffUpdatedPayload
	if err := json.Unmarshal(listEv.Payload, &listEvPayload); err != nil {
		t.Fatalf("unmarshal worktree.list EventDiffUpdated payload: %v", err)
	}
	if listEvPayload.WorktreeID != wt.ID || listEvPayload.TotalAdditions != 0 || listEvPayload.TotalDeletions != 0 {
		t.Fatalf("expected published EventDiffUpdated{wt=%s, 0, 0}, got %+v", wt.ID, listEvPayload)
	}

	afterListSess, err := srv.Store().GetSession(ctx, sessList.ID)
	if err != nil {
		t.Fatalf("GetSession after worktree.list: %v", err)
	}
	if afterListSess.Additions != 0 || afterListSess.Deletions != 0 {
		t.Fatalf("expected reconciled sessList counts 0/0, got +%d -%d", afterListSess.Additions, afterListSess.Deletions)
	}
	if !afterListSess.UpdatedAt.Equal(beforeListSess.UpdatedAt) {
		t.Fatalf("expected sessList UpdatedAt preserved (%v), got %v", beforeListSess.UpdatedAt, afterListSess.UpdatedAt)
	}
}

func TestEmitDiffClearsStaleSessionCountsWithoutBaseline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	repo := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: repo,
		Name: "emit-diff-no-baseline-repo",
	}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	if len(openRes.Worktrees) != 1 {
		t.Fatalf("expected 1 worktree, got %d", len(openRes.Worktrees))
	}
	wt := openRes.Worktrees[0]

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		WorktreeID: wt.ID,
		Title:      "Fresh LiveSession Clean Repo",
		Harness:    protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Seed stale non-zero diff stats in SQLite before any liveSession exists (hasDiffBaseline == false).
	if _, err := srv.Store().AppendEvent(ctx, sess.ID, "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     wt.ID,
		TotalAdditions: 15726,
		TotalDeletions: 3344,
	}); err != nil {
		t.Fatalf("seed stale diff: %v", err)
	}
	seeded, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession seeded: %v", err)
	}
	if seeded.Additions != 15726 || seeded.Deletions != 3344 {
		t.Fatalf("expected seeded counts 15726/3344, got +%d -%d", seeded.Additions, seeded.Deletions)
	}

	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sess.ID},
	}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	var sendRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: sess.ID,
		Prompt:    "check clean repo without diff baseline",
	}, &sendRes); err != nil {
		t.Fatalf("turn.send: %v", err)
	}

	diffEv := cli.WaitForEvent(t, 5*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sess.ID && env.Type == protocol.EventDiffUpdated
	})
	var diffPayload protocol.DiffUpdatedPayload
	if err := json.Unmarshal(diffEv.Payload, &diffPayload); err != nil {
		t.Fatalf("unmarshal EventDiffUpdated: %v", err)
	}
	if diffPayload.WorktreeID != wt.ID || diffPayload.TotalAdditions != 0 || diffPayload.TotalDeletions != 0 {
		t.Fatalf("expected EventDiffUpdated{wt=%s, 0, 0}, got %+v", wt.ID, diffPayload)
	}

	updated, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after turn: %v", err)
	}
	if updated.Additions != 0 || updated.Deletions != 0 {
		t.Fatalf("expected cleared session counts 0/0, got +%d -%d", updated.Additions, updated.Deletions)
	}
}

func TestIdleStoppedEventEvictsHandleAndResumesOnNextTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	drv := newMockDriver(protocol.HarnessCodex, false)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	repo := initGitRepo(t)
	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: repo,
		Name: "idle-stop-resume-repo",
	}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	wt := openRes.Worktrees[0]

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		WorktreeID: wt.ID,
		Title:      "Idle Stop Resume Session",
		Harness:    protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sess.ID},
	}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	// Run an initial turn so the session completes cleanly and persists its ResumeToken.
	var firstTurn protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: sess.ID,
		Prompt:    "initial turn",
	}, &firstTurn); err != nil {
		t.Fatalf("first turn.send: %v", err)
	}
	cli.WaitForEvent(t, 5*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sess.ID && env.Type == protocol.EventTurnCompleted && env.TurnID == firstTurn.TurnID
	})

	handles := drv.Handles()
	if len(handles) != 1 {
		t.Fatalf("expected 1 handle after first turn, got %d", len(handles))
	}
	firstHandle := handles[0]
	expectedToken := firstHandle.ResumeToken()
	if expectedToken == "" {
		t.Fatalf("expected non-empty resume token from first handle")
	}

	credPath := srv.PeerAuth().CredPathForSession(sess.ID)
	if credPath == "" {
		t.Fatalf("expected non-empty peer cred path for session %s", sess.ID)
	}
	if _, err := os.Stat(credPath); err != nil {
		t.Fatalf("expected peer cred file %q to exist while live: %v", credPath, err)
	}
	issuedToken := firstHandle.cfg.ExtraEnv["SKEIN_PEER_TOKEN"]
	if issuedToken == "" || !srv.PeerAuth().IsTokenValidForSession(issuedToken, sess.ID) {
		t.Fatalf("expected active peer token to be valid before idle exit")
	}

	beforeStop, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession before idle stop: %v", err)
	}
	if beforeStop.Status != protocol.SessionIdle {
		t.Fatalf("expected session idle before subprocess exit, got %q", beforeStop.Status)
	}

	// Sleep so any unwanted UpdatedAt bump on idle stop is observable.
	time.Sleep(25 * time.Millisecond)

	// Simulate an idle subprocess exiting cleanly and emitting EventSessionUpdated(SessionStopped).
	if err := firstHandle.cfg.Sink.Emit(ctx, protocol.EventSessionUpdated, "", protocol.Session{
		ID:     sess.ID,
		Status: protocol.SessionStopped,
	}); err != nil {
		t.Fatalf("emit idle stopped event: %v", err)
	}

	stoppedEv := cli.WaitForEvent(t, 5*time.Second, func(env protocol.EventEnvelope) bool {
		if env.SessionID != sess.ID || env.Type != protocol.EventSessionUpdated {
			return false
		}
		var payload protocol.Session
		return json.Unmarshal(env.Payload, &payload) == nil && payload.Status == protocol.SessionStopped
	})
	var stoppedPayload protocol.Session
	if err := json.Unmarshal(stoppedEv.Payload, &stoppedPayload); err != nil {
		t.Fatalf("unmarshal stopped EventSessionUpdated: %v", err)
	}
	if !stoppedPayload.UpdatedAt.Equal(beforeStop.UpdatedAt) {
		t.Fatalf("expected stopped event UpdatedAt preserved (%v), got %v", beforeStop.UpdatedAt, stoppedPayload.UpdatedAt)
	}

	afterStop, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after idle stop: %v", err)
	}
	if afterStop.Status != protocol.SessionStopped {
		t.Fatalf("expected session status stopped, got %q", afterStop.Status)
	}
	if !afterStop.UpdatedAt.Equal(beforeStop.UpdatedAt) {
		t.Fatalf("expected stored UpdatedAt preserved (%v), got %v", beforeStop.UpdatedAt, afterStop.UpdatedAt)
	}

	// Peer credential must be revoked and removed from disk upon eviction.
	if srv.PeerAuth().IsTokenValidForSession(issuedToken, sess.ID) {
		t.Fatalf("expected peer token to be revoked after idle stop eviction")
	}
	if _, err := os.Stat(credPath); !os.IsNotExist(err) {
		t.Fatalf("expected peer cred file %q to be removed after idle stop eviction, stat err=%v", credPath, err)
	}

	// Next StartTurn must seamlessly respawn a fresh handle with the persisted ResumeToken.
	var secondTurn protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: sess.ID,
		Prompt:    "second turn after idle exit",
	}, &secondTurn); err != nil {
		t.Fatalf("second turn.send: %v", err)
	}
	cli.WaitForEvent(t, 5*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sess.ID && env.Type == protocol.EventTurnCompleted && env.TurnID == secondTurn.TurnID
	})

	handles = drv.Handles()
	if len(handles) != 2 {
		t.Fatalf("expected fresh handle spawned on next turn (len=2), got %d", len(handles))
	}
	if handles[1].cfg.ResumeToken != expectedToken {
		t.Fatalf("expected respawned handle ResumeToken=%q, got %q", expectedToken, handles[1].cfg.ResumeToken)
	}

	afterResume, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after resume turn: %v", err)
	}
	if afterResume.Status != protocol.SessionIdle {
		t.Fatalf("expected session idle after resumed turn, got %q", afterResume.Status)
	}
}

func TestDaemonStartupCleansStalePeerCredsAndRecoversInterruptedSessions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	homeDir := t.TempDir()
	dbPath := filepath.Join(homeDir, "state.db")

	// Seed SQLite state as if a prior skeind process tree was force-killed.
	seedStore, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open seed store: %v", err)
	}
	proj := protocol.Project{
		ID:            "proj_startup",
		HostID:        "local",
		Name:          "startup-heal",
		RootPath:      filepath.Join(homeDir, "repo"),
		DefaultBranch: "main",
	}
	if err := seedStore.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	wt := protocol.WorktreeInfo{
		ID:        "wt_startup",
		ProjectID: proj.ID,
		Name:      "main",
		Path:      proj.RootPath,
		Branch:    "main",
		IsMain:    true,
	}
	if err := seedStore.UpsertWorktree(ctx, wt); err != nil {
		t.Fatalf("UpsertWorktree: %v", err)
	}

	seedSess := func(id, title string) {
		t.Helper()
		if err := seedStore.CreateSession(ctx, protocol.Session{
			ID:         id,
			ProjectID:  proj.ID,
			WorktreeID: wt.ID,
			HostID:     "local",
			Title:      title,
			Harness:    protocol.HarnessCodex,
			AccessMode: protocol.AccessAsk,
			Status:     protocol.SessionIdle,
		}); err != nil {
			t.Fatalf("CreateSession %s: %v", id, err)
		}
	}

	seedSess("sess_stale_err", "Idle Disconnect Error")
	seedSess("sess_orphan_run", "Orphan Running")
	seedSess("sess_real_turn_err", "Genuine Mid-Turn Error")

	if _, err := seedStore.AppendEvent(ctx, "sess_stale_err", "", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error:       *protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, "process killed", nil),
		Recoverable: true,
	}); err != nil {
		t.Fatalf("seed idle disconnect error: %v", err)
	}
	if _, err := seedStore.AppendEvent(ctx, "sess_orphan_run", "turn_orphan", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn_orphan",
		Prompt: "still running when killed",
	}); err != nil {
		t.Fatalf("seed orphan running: %v", err)
	}
	if _, err := seedStore.AppendEvent(ctx, "sess_real_turn_err", "turn_real", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error:       *protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, "real mid-turn failure", nil),
		Recoverable: true,
	}); err != nil {
		t.Fatalf("seed real mid-turn error: %v", err)
	}

	beforeStaleErr, err := seedStore.GetSession(ctx, "sess_stale_err")
	if err != nil {
		t.Fatalf("GetSession sess_stale_err: %v", err)
	}
	beforeOrphanRun, err := seedStore.GetSession(ctx, "sess_orphan_run")
	if err != nil {
		t.Fatalf("GetSession sess_orphan_run: %v", err)
	}
	if err := seedStore.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}

	// Seed a leftover peer credential file and an unrelated file in <homeDir>/run/.
	runDir := filepath.Join(homeDir, "run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatalf("mkdir runDir: %v", err)
	}
	staleCredPath := filepath.Join(runDir, "peer_sess_stale.json")
	if err := os.WriteFile(staleCredPath, []byte(`{"token":"stale"}`), 0o600); err != nil {
		t.Fatalf("write stale cred file: %v", err)
	}
	unrelatedPath := filepath.Join(runDir, "keep_me.txt")
	if err := os.WriteFile(unrelatedPath, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write unrelated file: %v", err)
	}

	time.Sleep(25 * time.Millisecond)

	// Start a fresh daemon.Server rooted at homeDir.
	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            homeDir,
		HostID:             "test-host",
		HostName:           "test-host",
		LoopbackListen:     "127.0.0.1:0",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{newMockDriver(protocol.HarnessCodex, false)},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
	}()

	// Stale peer_*.json file must be deleted, while non-peer files remain untouched.
	if _, err := os.Stat(staleCredPath); !os.IsNotExist(err) {
		t.Fatalf("expected stale cred file %q to be deleted on startup, stat err=%v", staleCredPath, err)
	}
	if _, err := os.Stat(unrelatedPath); err != nil {
		t.Fatalf("expected unrelated file %q to remain untouched: %v", unrelatedPath, err)
	}

	// Verify idle-disconnect error and orphan running sessions were healed to stopped preserving UpdatedAt.
	healedErr, err := srv.Store().GetSession(ctx, "sess_stale_err")
	if err != nil {
		t.Fatalf("GetSession healed sess_stale_err: %v", err)
	}
	if healedErr.Status != protocol.SessionStopped {
		t.Fatalf("sess_stale_err status = %q, want %q", healedErr.Status, protocol.SessionStopped)
	}
	if !healedErr.UpdatedAt.Equal(beforeStaleErr.UpdatedAt) {
		t.Fatalf("sess_stale_err updated_at changed: before=%v after=%v", beforeStaleErr.UpdatedAt, healedErr.UpdatedAt)
	}

	healedRun, err := srv.Store().GetSession(ctx, "sess_orphan_run")
	if err != nil {
		t.Fatalf("GetSession healed sess_orphan_run: %v", err)
	}
	if healedRun.Status != protocol.SessionStopped {
		t.Fatalf("sess_orphan_run status = %q, want %q", healedRun.Status, protocol.SessionStopped)
	}
	if !healedRun.UpdatedAt.Equal(beforeOrphanRun.UpdatedAt) {
		t.Fatalf("sess_orphan_run updated_at changed: before=%v after=%v", beforeOrphanRun.UpdatedAt, healedRun.UpdatedAt)
	}

	// Genuine mid-turn error session must remain error.
	untouchedErr, err := srv.Store().GetSession(ctx, "sess_real_turn_err")
	if err != nil {
		t.Fatalf("GetSession sess_real_turn_err: %v", err)
	}
	if untouchedErr.Status != protocol.SessionError {
		t.Fatalf("sess_real_turn_err status = %q, want %q", untouchedErr.Status, protocol.SessionError)
	}
}

type shutdownEmitDriver struct {
	*mockDriver
}

func (d *shutdownEmitDriver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	base, err := d.mockDriver.StartSession(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &shutdownEmitHandle{mockSessionHandle: base.(*mockSessionHandle)}, nil
}

type shutdownEmitHandle struct {
	*mockSessionHandle
}

func (h *shutdownEmitHandle) Close() error {
	// Simulate a subprocess reader racing to emit error + stopped events during daemon shutdown.
	_ = h.cfg.Sink.Emit(context.Background(), protocol.EventSessionError, "", protocol.SessionErrorPayload{
		Error:       *protocol.NewRPCError(protocol.CodeHarnessUnavailable, protocol.ErrHarnessUnavailable, "eof during shutdown", nil),
		Recoverable: true,
	})
	_ = h.cfg.Sink.Emit(context.Background(), protocol.EventSessionUpdated, "", protocol.Session{
		ID:     h.cfg.SessionID,
		Status: protocol.SessionStopped,
	})
	return h.mockSessionHandle.Close()
}

func TestShutdownDropsSpuriousSessionErrorAndStoppedEvents(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	homeDir := t.TempDir()
	drv := &shutdownEmitDriver{mockDriver: newMockDriver(protocol.HarnessCodex, false)}
	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            homeDir,
		HostID:             "test-host",
		HostName:           "test-host",
		LoopbackListen:     "127.0.0.1:0",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{drv},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}

	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repo := initGitRepo(t)
	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: repo,
		Name: "shutdown-guard-repo",
	}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}
	wt := openRes.Worktrees[0]

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID:  openRes.ID,
		WorktreeID: wt.ID,
		Title:      "Shutdown Guard Session",
		Harness:    protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sess.ID},
	}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}

	var sendRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: sess.ID,
		Prompt:    "quick turn before shutdown",
	}, &sendRes); err != nil {
		t.Fatalf("turn.send: %v", err)
	}
	cli.WaitForEvent(t, 5*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sess.ID && env.Type == protocol.EventTurnCompleted && env.TurnID == sendRes.TurnID
	})

	beforeShutdown, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession before shutdown: %v", err)
	}
	if beforeShutdown.Status != protocol.SessionIdle {
		t.Fatalf("expected idle before shutdown, got %q", beforeShutdown.Status)
	}

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		t.Fatalf("Server.Shutdown: %v", err)
	}

	reopened, err := store.Open(ctx, filepath.Join(homeDir, "state.db"))
	if err != nil {
		t.Fatalf("reopen state.db: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	afterShutdown, err := reopened.GetSession(ctx, sess.ID)
	if err != nil {
		t.Fatalf("GetSession after shutdown: %v", err)
	}
	if afterShutdown.Status != protocol.SessionIdle {
		t.Fatalf("expected session status to remain idle after shutdown, got %q", afterShutdown.Status)
	}
	if !afterShutdown.UpdatedAt.Equal(beforeShutdown.UpdatedAt) {
		t.Fatalf("expected UpdatedAt preserved across shutdown (%v), got %v", beforeShutdown.UpdatedAt, afterShutdown.UpdatedAt)
	}
	replayed, err := reopened.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: sess.ID,
		AfterSeq:  beforeShutdown.LastSeq,
	})
	if err != nil {
		t.Fatalf("ReplayEvents after shutdown: %v", err)
	}
	for _, ev := range replayed.Events {
		if ev.Type == protocol.EventSessionError || ev.Type == protocol.EventSessionUpdated {
			t.Fatalf("unexpected spurious shutdown event persisted: seq=%d type=%s payload=%s", ev.Seq, ev.Type, string(ev.Payload))
		}
	}
}

func TestOrchestratorSendMessageAutoReactivatesArchivedSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := &controlledDriver{kind: protocol.HarnessCodex, canSteer: true, blocking: false}
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repoDir := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repoDir}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	createAndArchive := func(title string) protocol.Session {
		t.Helper()
		var sess protocol.Session
		if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
			ProjectID: openRes.ID,
			Title:     title,
			Harness:   protocol.HarnessCodex,
		}, &sess); err != nil {
			t.Fatalf("session.create(%s): %v", title, err)
		}
		archTrue := true
		if err := cli.Call(ctx, protocol.MethodSessionArchive, daemon.SessionArchiveParams{
			SessionID: sess.ID,
			Archived:  &archTrue,
		}, nil); err != nil {
			t.Fatalf("session.archive(%s): %v", sess.ID, err)
		}
		got, err := srv.Store().GetSession(ctx, sess.ID)
		if err != nil || !got.Archived {
			t.Fatalf("expected %s archived in store, got %+v err=%v", sess.ID, got, err)
		}
		return got
	}

	// 1. turn.send on an archived session atomically unarchives it, emits EventSessionUpdated{Archived: false}
	//    BEFORE EventTurnStarted, and completes the turn cleanly.
	sessSend := createAndArchive("Archived Send Target")
	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sessSend.ID},
	}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}
	afterArchiveSeq := sessSend.LastSeq

	var sendRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID:   sessSend.ID,
		Prompt:      "wake up and continue",
		Delivery:    protocol.SendDeliveryAuto,
		ClientMsgID: "cmsg-arch-send-1",
	}, &sendRes); err != nil {
		t.Fatalf("turn.send on archived session: %v", err)
	}
	if sendRes.Action != "started" || sendRes.TurnID == "" {
		t.Fatalf("unexpected turn.send result: %+v", sendRes)
	}

	cli.WaitForEvent(t, 5*time.Second, func(env protocol.EventEnvelope) bool {
		return env.SessionID == sessSend.ID && env.Type == protocol.EventTurnStarted && env.TurnID == sendRes.TurnID
	})

	replayed, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: sessSend.ID,
		AfterSeq:  afterArchiveSeq,
		Limit:     50,
	})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	var unarchiveSeq, turnStartSeq uint64
	for _, env := range replayed.Events {
		switch env.Type {
		case protocol.EventSessionUpdated:
			var p protocol.Session
			if err := json.Unmarshal(env.Payload, &p); err == nil && !p.Archived && unarchiveSeq == 0 {
				unarchiveSeq = env.Seq
			}
		case protocol.EventTurnStarted:
			if turnStartSeq == 0 {
				turnStartSeq = env.Seq
			}
		}
	}
	if unarchiveSeq == 0 || turnStartSeq == 0 {
		t.Fatalf("expected both unarchive EventSessionUpdated and EventTurnStarted in replay, got unarchiveSeq=%d turnStartSeq=%d events=%+v", unarchiveSeq, turnStartSeq, replayed.Events)
	}
	if unarchiveSeq >= turnStartSeq {
		t.Fatalf("expected EventSessionUpdated(archived=false) seq (%d) < EventTurnStarted seq (%d)", unarchiveSeq, turnStartSeq)
	}
	persistedSend, err := srv.Store().GetSession(ctx, sessSend.ID)
	if err != nil || persistedSend.Archived {
		t.Fatalf("expected sessSend unarchived in store, got %+v err=%v", persistedSend, err)
	}

	// 2. turn.start on an archived session also auto-reactivates it.
	sessStart := createAndArchive("Archived Start Target")
	var startRes daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sessStart.ID,
			Prompt:    "start directly on archived",
		},
		ClientMsgID: "cmsg-arch-start-1",
	}, &startRes); err != nil {
		t.Fatalf("turn.start on archived session: %v", err)
	}
	persistedStart, err := srv.Store().GetSession(ctx, sessStart.ID)
	if err != nil || persistedStart.Archived {
		t.Fatalf("expected sessStart unarchived after turn.start, got %+v err=%v", persistedStart, err)
	}

	// 3. turn.queue on an archived session also auto-reactivates it.
	sessQueue := createAndArchive("Archived Queue Target")
	var qRes protocol.QueueTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnQueue, protocol.QueueTurnParams{
		SessionID: sessQueue.ID,
		Prompt:    "queue directly on archived",
	}, &qRes); err != nil {
		t.Fatalf("turn.queue on archived session: %v", err)
	}
	persistedQueue, err := srv.Store().GetSession(ctx, sessQueue.ID)
	if err != nil || persistedQueue.Archived {
		t.Fatalf("expected sessQueue unarchived after turn.queue, got %+v err=%v", persistedQueue, err)
	}

	// 4. annotations.submit on an archived session also auto-reactivates it.
	sessAnn := createAndArchive("Archived Annotations Target")
	var annRes daemon.SubmitAnnotationsRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnSubmitAnnotations, daemon.SubmitAnnotationsRPCParams{
		SubmitAnnotationsParams: protocol.SubmitAnnotationsParams{
			SessionID: sessAnn.ID,
			Prompt:    "fix this line",
			Annotations: []protocol.InlineAnnotation{
				{ID: "ann-1", FilePath: "README.md", Side: "new", Line: 1, Comment: "clarify"},
			},
		},
	}, &annRes); err != nil {
		t.Fatalf("annotations.submit on archived session: %v", err)
	}
	persistedAnn, err := srv.Store().GetSession(ctx, sessAnn.ID)
	if err != nil || persistedAnn.Archived {
		t.Fatalf("expected sessAnn unarchived after annotations.submit, got %+v err=%v", persistedAnn, err)
	}

	// 5. Peer-originated turns (StartPeerTurn / QueuePeerTurn) must NOT silently unarchive an archived session.
	sessPeer := createAndArchive("Archived Peer Guard")
	if _, err := srv.Orchestrator().StartPeerTurn(ctx, protocol.StartTurnParams{
		SessionID: sessPeer.ID,
		Prompt:    "peer ping",
	}, 1); err != nil {
		t.Fatalf("StartPeerTurn: %v", err)
	}
	persistedPeer, err := srv.Store().GetSession(ctx, sessPeer.ID)
	if err != nil || !persistedPeer.Archived {
		t.Fatalf("expected StartPeerTurn to preserve Archived=true, got %+v err=%v", persistedPeer, err)
	}
}

type startSessionEmitDriver struct {
	*mockDriver
}

func (d *startSessionEmitDriver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	base, err := d.mockDriver.StartSession(ctx, cfg)
	if err != nil {
		return nil, err
	}
	// Simulate a harness (e.g. Codex / ACP / OMP) emitting EventSessionUpdated immediately during StartSession.
	_ = cfg.Sink.Emit(ctx, protocol.EventSessionUpdated, "", protocol.Session{
		ID:     cfg.SessionID,
		Status: protocol.SessionIdle,
		Model:  "gpt-5.3-codex",
	})
	return base, nil
}

func TestOrchestratorSendMessageAutoReactivatesBeforeStartSessionEvents(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	drv := &startSessionEmitDriver{mockDriver: newMockDriver(protocol.HarnessCodex, false)}
	srv, _ := startTestServer(t, daemon.Config{
		Drivers:            []adapter.Driver{drv},
		SkipCatalogPrewarm: true,
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	repoDir := initGitRepo(t)

	var openRes daemon.ProjectOpenResult
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{Path: repoDir}, &openRes); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: openRes.ID,
		Title:     "Archived StartSession Emit",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}
	archTrue := true
	if err := cli.Call(ctx, protocol.MethodSessionArchive, daemon.SessionArchiveParams{
		SessionID: sess.ID,
		Archived:  &archTrue,
	}, nil); err != nil {
		t.Fatalf("session.archive: %v", err)
	}
	archivedSess, err := srv.Store().GetSession(ctx, sess.ID)
	if err != nil || !archivedSess.Archived {
		t.Fatalf("expected archived session in store, got %+v err=%v", archivedSess, err)
	}
	afterArchiveSeq := archivedSess.LastSeq

	if err := cli.Call(ctx, protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{
		SessionIDs: []string{sess.ID},
		AfterSeq:   afterArchiveSeq,
	}, nil); err != nil {
		t.Fatalf("events.subscribe: %v", err)
	}
	// Drain any duplicate <= afterArchiveSeq replay frame before turn.send starts.
drainPreSend:
	for {
		select {
		case <-cli.eventsCh:
		case <-time.After(30 * time.Millisecond):
			break drainPreSend
		}
	}

	var sendRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID:   sess.ID,
		Prompt:      "resume archived thread cleanly",
		Delivery:    protocol.SendDeliveryAuto,
		ClientMsgID: "cmsg-no-archived-leak",
	}, &sendRes); err != nil {
		t.Fatalf("turn.send: %v", err)
	}

	// Wait until turn completes while inspecting every live event pushed after turn.send began.
	sawLiveUnarchive := false
	deadline := time.After(5 * time.Second)
	for done := false; !done; {
		select {
		case env := <-cli.eventsCh:
			if env.SessionID != sess.ID || env.Seq <= afterArchiveSeq {
				continue
			}
			if env.Type == protocol.EventSessionUpdated {
				var updated protocol.Session
				if err := json.Unmarshal(env.Payload, &updated); err != nil {
					t.Fatalf("unmarshal live EventSessionUpdated: %v", err)
				}
				if updated.Archived {
					t.Fatalf("regression: live EventSessionUpdated{Archived: true} emitted after turn.send started (seq=%d payload=%s)", env.Seq, string(env.Payload))
				}
				sawLiveUnarchive = true
			}
			if env.Type == protocol.EventTurnCompleted && env.TurnID == sendRes.TurnID {
				done = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for EventTurnCompleted after auto-reactivate")
		}
	}
	if !sawLiveUnarchive {
		t.Fatal("expected live EventSessionUpdated{Archived: false} during auto-reactivate")
	}

	replayed, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: sess.ID,
		AfterSeq:  afterArchiveSeq,
		Limit:     100,
	})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	var sessionUpdateCount int
	for _, env := range replayed.Events {
		if env.Type == protocol.EventSessionUpdated {
			sessionUpdateCount++
			var updated protocol.Session
			if err := json.Unmarshal(env.Payload, &updated); err != nil {
				t.Fatalf("unmarshal replayed EventSessionUpdated: %v", err)
			}
			if updated.Archived {
				t.Fatalf("regression: persisted EventSessionUpdated{Archived: true} at seq=%d after turn.send started", env.Seq)
			}
		}
	}
	if sessionUpdateCount < 2 {
		t.Fatalf("expected both reactivate and StartSession EventSessionUpdated events with Archived=false, got %d", sessionUpdateCount)
	}

	// Pre-validation check: sending to an archived session with an unavailable harness driver
	// must fail with CodeHarnessUnavailable WITHOUT unarchiving the session.
	badSess := protocol.Session{
		ID:         "sess_archived_missing_drv",
		ProjectID:  openRes.ID,
		WorktreeID: openRes.Worktrees[0].ID,
		HostID:     "local",
		Title:      "Archived Unavailable Driver",
		Harness:    protocol.HarnessOMP,
		AccessMode: protocol.AccessAsk,
		Status:     protocol.SessionStopped,
		Archived:   true,
	}
	if err := srv.Store().CreateSession(ctx, badSess); err != nil {
		t.Fatalf("Store.CreateSession(omp): %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodSessionArchive, daemon.SessionArchiveParams{
		SessionID: badSess.ID,
		Archived:  &archTrue,
	}, nil); err != nil {
		t.Fatalf("session.archive(omp): %v", err)
	}
	badArchived, err := srv.Store().GetSession(ctx, badSess.ID)
	if err != nil || !badArchived.Archived {
		t.Fatalf("expected badSess archived, got %+v err=%v", badArchived, err)
	}
	err = cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: badSess.ID,
		Prompt:    "should fail pre-validation",
	}, &sendRes)
	if err == nil {
		t.Fatal("expected turn.send on unavailable harness to fail")
	}
	stillArchived, gErr := srv.Store().GetSession(ctx, badSess.ID)
	if gErr != nil || !stillArchived.Archived {
		t.Fatalf("expected failed pre-validation to leave Archived=true untouched, got %+v err=%v", stillArchived, gErr)
	}
	badReplay, rErr := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: badSess.ID,
		AfterSeq:  badArchived.LastSeq,
	})
	if rErr != nil || len(badReplay.Events) != 0 {
		t.Fatalf("expected 0 events appended after failed pre-validation, got events=%+v err=%v", badReplay.Events, rErr)
	}
}
