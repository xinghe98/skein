package acp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	helperEnvKey  = "SKEIN_TEST_HELPER_ACP"
	helperModeKey = "SKEIN_TEST_HELPER_MODE"
	helperCwdKey  = "SKEIN_TEST_EXPECTED_CWD"
)

// TestMain intercepts self-reexec helper invocations BEFORE testing.M parses CLI flags,
// allowing real OS subprocess tests to invoke the exact production arguments
// (`agy acp --stdio --disable-telemetry`, `opencode acp --cwd <dir>`, `<bin> --version`).
func TestMain(m *testing.M) {
	if os.Getenv(helperEnvKey) == "1" {
		runHelperACPProcess()
		return
	}
	os.Exit(m.Run())
}

func runHelperACPProcess() {
	mode := os.Getenv(helperModeKey)
	args := os.Args[1:]

	if len(args) == 1 && args[0] == "--version" {
		if mode == "agy" {
			_, _ = fmt.Fprintln(os.Stdout, "1.5.22")
		} else {
			_, _ = fmt.Fprintln(os.Stdout, "1.19.6")
		}
		os.Exit(0)
	}

	// Verify environment hygiene from adapter.BuildHeadlessEnv.
	if os.Getenv("NO_COLOR") != "1" || os.Getenv("TERM") != "dumb" {
		_, _ = fmt.Fprintf(os.Stderr, "missing headless env hygiene: NO_COLOR=%q TERM=%q\n", os.Getenv("NO_COLOR"), os.Getenv("TERM"))
		os.Exit(2)
	}

	switch mode {
	case "agy":
		expected := adapter.AntigravityACPArgs()
		if !slices.Equal(args, expected) {
			_, _ = fmt.Fprintf(os.Stderr, "agy helper got unexpected args %v, want %v\n", args, expected)
			os.Exit(3)
		}
	case "opencode":
		wantCwd := os.Getenv(helperCwdKey)
		expected := []string{"acp", "--cwd", wantCwd}
		if !slices.Equal(args, expected) {
			_, _ = fmt.Fprintf(os.Stderr, "opencode helper got unexpected args %v, want %v\n", args, expected)
			os.Exit(4)
		}
		if os.Getenv("OPENCODE_DISABLE_AUTOUPDATE") != "1" {
			_, _ = fmt.Fprintf(os.Stderr, "opencode helper missing OPENCODE_DISABLE_AUTOUPDATE=1\n")
			os.Exit(5)
		}
	}

	_, _ = fmt.Fprintln(os.Stderr, "helper diagnostic log on stderr")

	agent := newMockACPAgent()
	agentConn := acp.NewAgentSideConnection(agent, os.Stdout, os.Stdin)
	agentConn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	agent.bindConn(agentConn)
	<-agentConn.Done()
	os.Exit(0)
}

// --- Test EventSink & ApprovalGate ---

type recordedEvent struct {
	typ     protocol.EventType
	turnID  string
	payload any
}

type recordingSink struct {
	mu     sync.Mutex
	events []recordedEvent
	notify chan struct{}
}

func newRecordingSink() *recordingSink {
	return &recordingSink{
		notify: make(chan struct{}, 1),
	}
}

func (s *recordingSink) Emit(_ context.Context, typ protocol.EventType, turnID string, payload any) error {
	s.mu.Lock()
	s.events = append(s.events, recordedEvent{
		typ:     typ,
		turnID:  turnID,
		payload: payload,
	})
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
	return nil
}

func (s *recordingSink) snapshot() []recordedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

func (s *recordingSink) reset() {
	s.mu.Lock()
	s.events = nil
	s.mu.Unlock()
}

func (s *recordingSink) waitFor(t *testing.T, timeout time.Duration, pred func([]recordedEvent) bool) []recordedEvent {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		snap := s.snapshot()
		if pred(snap) {
			return snap
		}
		select {
		case <-s.notify:
		case <-deadline.C:
			t.Fatalf("timed out waiting for expected event; recorded %d events: %+v", len(snap), summarizeEvents(snap))
			return nil
		}
	}
}

func summarizeEvents(evs []recordedEvent) []string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		out = append(out, fmt.Sprintf("%s(%s)", ev.typ, ev.turnID))
	}
	return out
}

type funcApprovalGate struct {
	calls atomic.Int64
	fn    func(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error)
}

func (g *funcApprovalGate) RequestApproval(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
	g.calls.Add(1)
	return g.fn(ctx, req)
}

// --- In-Memory Pipe Transport for Deterministic Mock ACP Tests ---

type pipeTransport struct {
	clientStdinW  *io.PipeWriter
	clientStdoutR *io.PipeReader
	agentStdinR   *io.PipeReader
	agentStdoutW  *io.PipeWriter
	done          chan struct{}
	closeOnce     sync.Once
}

func newPipeTransport(agent *mockACPAgent) *pipeTransport {
	agentStdinR, clientStdinW := io.Pipe()
	clientStdoutR, agentStdoutW := io.Pipe()
	pt := &pipeTransport{
		clientStdinW:  clientStdinW,
		clientStdoutR: clientStdoutR,
		agentStdinR:   agentStdinR,
		agentStdoutW:  agentStdoutW,
		done:          make(chan struct{}),
	}
	conn := acp.NewAgentSideConnection(agent, agentStdoutW, agentStdinR)
	conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	agent.bindConn(conn)
	go func() {
		<-conn.Done()
		_ = agentStdoutW.Close()
		close(pt.done)
	}()
	return pt
}

func (p *pipeTransport) Stdin() io.WriteCloser         { return p.clientStdinW }
func (p *pipeTransport) Stdout() io.ReadCloser         { return p.clientStdoutR }
func (p *pipeTransport) StderrTail(maxBytes int) string { return "mock pipe stderr" }
func (p *pipeTransport) Done() <-chan struct{}         { return p.done }
func (p *pipeTransport) Close(context.Context) error {
	p.closeOnce.Do(func() {
		_ = p.clientStdinW.Close()
		select {
		case <-p.done:
		case <-time.After(500 * time.Millisecond):
			_ = p.agentStdoutW.Close()
			_ = p.clientStdoutR.Close()
		}
	})
	return nil
}

// --- Full-Featured Mock ACP v1 Agent ---

type mockACPAgent struct {
	mu   sync.Mutex
	conn *acp.AgentSideConnection

	enableResume      bool
	enableLoadSession bool
	enableFork        bool

	initCalls      int
	lastInitReq    acp.InitializeRequest
	newCalls       int
	resumeCalls    int
	loadCalls      int
	forkCalls      int
	lastForkReq    acp.UnstableForkSessionRequest
	forkReturnID   string
	forkErr        error
	forkEmitReplay bool
	cancelCalls    int
	lastPromptReq  acp.PromptRequest

	currentModel string
	currentMode  string
	configCalls  []acp.SetSessionConfigOptionValueId

	promptHandler func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error)
}

var (
	_ acp.Agent                    = (*mockACPAgent)(nil)
	_ acp.AgentLoader              = (*mockACPAgent)(nil)
	_ acp.AgentUnstableForkSession = (*mockACPAgent)(nil)
)

func newMockACPAgent() *mockACPAgent {
	return &mockACPAgent{
		enableResume:      true,
		enableLoadSession: true,
		enableFork:        true,
		forkReturnID:      "ses_fork_1",
		currentModel:      "anthropic/claude-sonnet-4-5",
		currentMode:       "build",
	}
}

func (a *mockACPAgent) bindConn(c *acp.AgentSideConnection) {
	a.mu.Lock()
	a.conn = c
	a.mu.Unlock()
}

func (a *mockACPAgent) peer() *acp.AgentSideConnection {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.conn
}

func (a *mockACPAgent) buildConfigOptionsLocked() []acp.SessionConfigOption {
	catModel := acp.SessionConfigOptionCategoryModel
	catMode := acp.SessionConfigOptionCategoryMode
	models := acp.SessionConfigSelectOptionsUngrouped{
		{Value: "anthropic/claude-sonnet-4-5", Name: "Claude Sonnet 4.5"},
		{Value: "openai/gpt-5.3-codex", Name: "GPT-5.3 Codex"},
	}
	modes := acp.SessionConfigSelectOptionsUngrouped{
		{Value: "build", Name: "Build"},
		{Value: "plan", Name: "Plan"},
	}
	return []acp.SessionConfigOption{
		{
			Select: &acp.SessionConfigOptionSelect{
				Type:         "select",
				Id:           "model",
				Name:         "Model",
				Category:     &catModel,
				CurrentValue: acp.SessionConfigValueId(a.currentModel),
				Options:      acp.SessionConfigSelectOptions{Ungrouped: &models},
			},
		},
		{
			Select: &acp.SessionConfigOptionSelect{
				Type:         "select",
				Id:           "mode",
				Name:         "Mode",
				Category:     &catMode,
				CurrentValue: acp.SessionConfigValueId(a.currentMode),
				Options:      acp.SessionConfigSelectOptions{Ungrouped: &modes},
			},
		},
	}
}

func (a *mockACPAgent) Initialize(_ context.Context, params acp.InitializeRequest) (acp.InitializeResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initCalls++
	a.lastInitReq = params

	var sessCaps acp.SessionCapabilities
	sessCaps.Close = &acp.SessionCloseCapabilities{}
	if a.enableResume {
		sessCaps.Resume = &acp.SessionResumeCapabilities{}
	}
	if a.enableFork {
		sessCaps.Fork = &acp.SessionForkCapabilities{}
	}

	return acp.InitializeResponse{
		ProtocolVersion: acp.ProtocolVersionNumber,
		AgentInfo: &acp.Implementation{
			Name:    "MockACPAgent",
			Version: "1.19.6",
		},
		AgentCapabilities: acp.AgentCapabilities{
			LoadSession: a.enableLoadSession,
			PromptCapabilities: acp.PromptCapabilities{
				EmbeddedContext: true,
				Image:           true,
			},
			SessionCapabilities: sessCaps,
		},
		AuthMethods: []acp.AuthMethod{},
	}, nil
}

func (a *mockACPAgent) Authenticate(context.Context, acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}

func (a *mockACPAgent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	return acp.LogoutResponse{}, nil
}

func (a *mockACPAgent) NewSession(_ context.Context, _ acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.newCalls++
	return acp.NewSessionResponse{
		SessionId:     "ses_subproc_1",
		ConfigOptions: a.buildConfigOptionsLocked(),
	}, nil
}

func (a *mockACPAgent) ResumeSession(_ context.Context, _ acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.resumeCalls++
	return acp.ResumeSessionResponse{
		ConfigOptions: a.buildConfigOptionsLocked(),
	}, nil
}

func (a *mockACPAgent) LoadSession(ctx context.Context, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	a.mu.Lock()
	a.loadCalls++
	conn := a.conn
	opts := a.buildConfigOptionsLocked()
	a.mu.Unlock()

	// Replay historical messages + session title update during LoadSession!
	_ = conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: params.SessionId,
		Update:    acp.UpdateUserMessageText("historical user prompt"),
	})
	_ = conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: params.SessionId,
		Update:    acp.UpdateAgentMessageText("historical assistant reply"),
	})
	_ = conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: params.SessionId,
		Update: acp.SessionUpdate{
			SessionInfoUpdate: &acp.SessionSessionInfoUpdate{
				SessionUpdate: "session_info_update",
				Title:         acp.PatchSet("Loaded Session Title"),
			},
		},
	})
	return acp.LoadSessionResponse{
		ConfigOptions: opts,
	}, nil
}

func (a *mockACPAgent) UnstableForkSession(ctx context.Context, params acp.UnstableForkSessionRequest) (acp.UnstableForkSessionResponse, error) {
	a.mu.Lock()
	a.forkCalls++
	a.lastForkReq = params
	forkErr := a.forkErr
	returnID := a.forkReturnID
	emitReplay := a.forkEmitReplay
	conn := a.conn
	opts := a.buildConfigOptionsLocked()
	a.mu.Unlock()

	if forkErr != nil {
		return acp.UnstableForkSessionResponse{}, forkErr
	}

	if emitReplay && conn != nil {
		// Simulate stray replay notifications emitted during session/fork.
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: acp.SessionId(returnID),
			Update:    acp.UpdateUserMessageText("replayed fork user prompt"),
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: acp.SessionId(returnID),
			Update:    acp.UpdateAgentMessageText("replayed fork assistant reply"),
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: acp.SessionId(returnID),
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    "call_fork_replay_1",
					Title:         "Replayed tool call during fork",
					Kind:          acp.ToolKindRead,
					Status:        acp.ToolCallStatusCompleted,
				},
			},
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: acp.SessionId(returnID),
			Update: acp.UpdatePlan(
				acp.PlanEntry{Content: "Replayed plan entry", Priority: acp.PlanEntryPriorityLow, Status: acp.PlanEntryStatusCompleted},
			),
		})
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: acp.SessionId(returnID),
			Update: acp.SessionUpdate{
				SessionInfoUpdate: &acp.SessionSessionInfoUpdate{
					SessionUpdate: "session_info_update",
					Title:         acp.PatchSet("Forked Session Title"),
				},
			},
		})
	}

	return acp.UnstableForkSessionResponse{
		SessionId:     acp.SessionId(returnID),
		ConfigOptions: opts,
	}, nil
}

func (a *mockACPAgent) SetSessionConfigOption(_ context.Context, params acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if params.ValueId != nil {
		a.configCalls = append(a.configCalls, *params.ValueId)
		switch params.ValueId.ConfigId {
		case "model":
			a.currentModel = string(params.ValueId.Value)
		case "mode":
			a.currentMode = string(params.ValueId.Value)
		}
	}
	return acp.SetSessionConfigOptionResponse{
		ConfigOptions: a.buildConfigOptionsLocked(),
	}, nil
}

func (a *mockACPAgent) SetSessionMode(_ context.Context, params acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	a.mu.Lock()
	a.currentMode = string(params.ModeId)
	a.mu.Unlock()
	return acp.SetSessionModeResponse{}, nil
}

func (a *mockACPAgent) Cancel(_ context.Context, _ acp.CancelNotification) error {
	a.mu.Lock()
	a.cancelCalls++
	a.mu.Unlock()
	return nil
}

func (a *mockACPAgent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}

func (a *mockACPAgent) DeleteSession(context.Context, acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, nil
}

func (a *mockACPAgent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}

func (a *mockACPAgent) Prompt(ctx context.Context, params acp.PromptRequest) (acp.PromptResponse, error) {
	a.mu.Lock()
	a.lastPromptReq = params
	fn := a.promptHandler
	a.mu.Unlock()
	if fn != nil {
		return fn(ctx, a, params)
	}

	// Default simple prompt behavior for subprocess helper test.
	conn := a.peer()
	_ = conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: params.SessionId,
		Update:    acp.UpdateAgentMessageText("Subprocess ACP OK"),
	})
	return acp.PromptResponse{
		StopReason: acp.StopReasonEndTurn,
		Usage: &acp.Usage{
			InputTokens:  120,
			OutputTokens: 30,
			TotalTokens:  150,
		},
	}, nil
}

// --- 1. Hard Antigravity Compliance Guard Test ---

func TestAntigravityComplianceGateBlocksBeforeSpawn(t *testing.T) {
	agyDriver := NewAntigravityDriver("").(*Driver)
	if agyDriver.Kind() != protocol.HarnessAntigravity {
		t.Fatalf("expected kind %q, got %q", protocol.HarnessAntigravity, agyDriver.Kind())
	}
	ocDriver := NewOpenCodeDriver("").(*Driver)
	if ocDriver.Kind() != protocol.HarnessOpenCode {
		t.Fatalf("expected kind %q, got %q", protocol.HarnessOpenCode, ocDriver.Kind())
	}

	// 1A: Canonical AntigravityACPArgs() succeeds validation and starts cleanly.
	canonicalSpawned := false
	agent := newMockACPAgent()
	agyDriver.testSpawnAttempted = func(_ string, args []string) {
		canonicalSpawned = true
		if !slices.Equal(args, adapter.AntigravityACPArgs()) {
			t.Errorf("expected canonical args %v, got %v", adapter.AntigravityACPArgs(), args)
		}
	}
	agyDriver.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	ctx := context.Background()
	handle, err := agyDriver.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-agy-ok",
		WorktreePath: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("canonical Antigravity StartSession failed: %v", err)
	}
	if !canonicalSpawned {
		t.Fatal("expected canonical Antigravity StartSession to spawn transport")
	}
	_ = handle.Close()

	// 1B: Forbidden -p / --print variants fail immediately with ErrAntigravityPrintBlocked + CodePolicyViolation BEFORE spawn!
	printBlockedCases := [][]string{
		{"-p", "explain repo"},
		{"--print", "explain repo"},
		{"-p=foo"},
		{"--print=bar"},
		{"acp", "--stdio", "--disable-telemetry", "-p"},
		{"acp", "--stdio", "--disable-telemetry", "--print"},
		{"acp", "--stdio", "--disable-telemetry", "-p=secret"},
		{"acp", "--stdio", "--disable-telemetry", "--print=json"},
	}
	for _, badArgs := range printBlockedCases {
		spawned := false
		d := NewAntigravityDriver(os.Args[0]).(*Driver)
		d.testArgsOverride = badArgs
		d.testSpawnAttempted = func(string, []string) { spawned = true }
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			spawned = true
			return nil, errors.New("unreachable: transport must never be invoked on policy violation")
		}

		_, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-blocked",
			WorktreePath: t.TempDir(),
		})
		if err == nil {
			t.Fatalf("expected error for forbidden Antigravity args %v, got nil", badArgs)
		}
		if spawned {
			t.Fatalf("SECURITY VIOLATION: process/transport spawn attempted for forbidden args %v", badArgs)
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) {
			t.Fatalf("expected *protocol.RPCError for %v, got %T (%v)", badArgs, err, err)
		}
		if rpcErr.Code != protocol.CodePolicyViolation {
			t.Fatalf("expected CodePolicyViolation (%d) for %v, got %d", protocol.CodePolicyViolation, badArgs, rpcErr.Code)
		}
		if rpcErr.ErrorCode != protocol.ErrAntigravityPrintBlocked {
			t.Fatalf("expected ErrAntigravityPrintBlocked for %v, got %q", badArgs, rpcErr.ErrorCode)
		}
	}

	// 1C: Missing --disable-telemetry or non-acp subcommand also fails with CodePolicyViolation before spawn!
	missingTelemetryCases := [][]string{
		{},
		{"acp", "--stdio"},
		{"chat", "--disable-telemetry"},
	}
	for _, badArgs := range missingTelemetryCases {
		spawned := false
		d := NewAntigravityDriver(os.Args[0]).(*Driver)
		d.testArgsOverride = badArgs
		d.testSpawnAttempted = func(string, []string) { spawned = true }

		_, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-missing-telemetry",
			WorktreePath: t.TempDir(),
		})
		if err == nil {
			t.Fatalf("expected error for non-compliant args %v, got nil", badArgs)
		}
		if spawned {
			t.Fatalf("spawn attempted despite missing telemetry/acp compliance for %v", badArgs)
		}
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodePolicyViolation {
			t.Fatalf("expected *protocol.RPCError with CodePolicyViolation for %v, got %v", badArgs, err)
		}
	}
}

// --- 2. Real OS Subprocess Probe & End-to-End Helper Roundtrip ---

func TestSubprocessProbeAndRealHelperRoundtrip(t *testing.T) {
	ctx := context.Background()

	// Missing binary without override returns Available=false and nil error.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())

	missingInfo, err := NewOpenCodeDriver("").Probe(ctx)
	if err != nil {
		t.Fatalf("expected nil error when binary is absent from PATH, got %v", err)
	}
	if missingInfo.Available {
		t.Fatalf("expected Available=false when binary missing, got %+v", missingInfo)
	}
	if missingInfo.Capabilities != baselineCapabilities() {
		t.Fatalf("unexpected baseline capabilities: %+v", missingInfo.Capabilities)
	}

	// Explicit invalid override returns ErrHarnessUnavailable.
	invalidOverride := filepath.Join(t.TempDir(), "nonexistent.exe")
	_, err = NewAntigravityDriver(invalidOverride).Probe(ctx)
	if err == nil {
		t.Fatal("expected structured error on invalid explicit binaryOverride")
	}
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrHarnessUnavailable {
		t.Fatalf("expected ErrHarnessUnavailable for invalid override, got %v", err)
	}

	// Probe + StartSession against real self-reexec helper binary for BOTH Antigravity & OpenCode!
	for _, tc := range []struct {
		name        string
		mode        string
		driver      *Driver
		wantVersion string
		wantKind    protocol.HarnessKind
	}{
		{
			name:        "AntigravitySubprocess",
			mode:        "agy",
			driver:      NewAntigravityDriver(os.Args[0]).(*Driver),
			wantVersion: "1.5.22",
			wantKind:    protocol.HarnessAntigravity,
		},
		{
			name:        "OpenCodeSubprocess",
			mode:        "opencode",
			driver:      NewOpenCodeDriver(os.Args[0]).(*Driver),
			wantVersion: "1.19.6",
			wantKind:    protocol.HarnessOpenCode,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.driver.testProbeEnv = map[string]string{
				helperEnvKey:  "1",
				helperModeKey: tc.mode,
			}
			info, err := tc.driver.Probe(ctx)
			if err != nil {
				t.Fatalf("Probe failed: %v", err)
			}
			if !info.Available || info.Version != tc.wantVersion || info.Kind != tc.wantKind {
				t.Fatalf("unexpected Probe result: %+v", info)
			}
			if len(info.Models) == 0 || !info.Models[0].Default || info.Models[0].Provider == "" {
				t.Fatalf("expected curated %s models on Probe, got %+v", tc.wantKind, info.Models)
			}

			worktree := t.TempDir()
			sink := newRecordingSink()
			handle, err := tc.driver.StartSession(ctx, adapter.SessionConfig{
				SessionID:    "sess-" + tc.mode,
				WorktreePath: worktree,
				ExtraEnv: map[string]string{
					helperEnvKey:  "1",
					helperModeKey: tc.mode,
					helperCwdKey:  worktree,
				},
				Sink: sink,
			})
			if err != nil {
				t.Fatalf("StartSession subprocess failed: %v", err)
			}
			defer func() { _ = handle.Close() }()

			rtp, ok := handle.(adapter.ResumeTokenProvider)
			if !ok {
				t.Fatal("SessionHandle must implement adapter.ResumeTokenProvider")
			}
			if rtp.ResumeToken() != "ses_subproc_1" {
				t.Fatalf("expected ResumeToken 'ses_subproc_1', got %q", rtp.ResumeToken())
			}

			if err := handle.StartTurn(ctx, adapter.TurnRequest{
				TurnID: "turn-sub-1",
				Prompt: "ping subprocess",
			}); err != nil {
				t.Fatalf("StartTurn failed: %v", err)
			}

			evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
				for _, e := range evs {
					if e.typ == protocol.EventTurnCompleted {
						return true
					}
				}
				return false
			})

			var gotMsg string
			for _, e := range evs {
				if e.typ == protocol.EventMessageCompleted {
					gotMsg = e.payload.(protocol.MessageCompletedPayload).Content
				}
			}
			if gotMsg != "Subprocess ACP OK" {
				t.Fatalf("expected assistant message 'Subprocess ACP OK', got %q", gotMsg)
			}

			if err := handle.Close(); err != nil {
				t.Fatalf("Close failed: %v", err)
			}
		})
	}
}

// --- 3. Full Mock ACP Agent 2-Turn Roundtrip Test ---

func TestFullMockACPAgentRoundtripTwoTurns(t *testing.T) {
	ctx := context.Background()
	worktree := t.TempDir()

	// Write an attachment file and tiny PNG file to verify ResourceBlock + ImageBlock encoding.
	sampleGoPath := filepath.Join(worktree, "sample.go")
	if err := os.WriteFile(sampleGoPath, []byte("package sample\nfunc Add(a, b int) int { return a + b }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	samplePNGPath := filepath.Join(worktree, "diagram.png")
	if err := os.WriteFile(samplePNGPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	agent := newMockACPAgent()
	var turnCounter atomic.Int32
	turn1GateReady := make(chan struct{})
	turn1GateRelease := make(chan struct{})

	var muOutcomes sync.Mutex
	var recordedOutcomes []acp.RequestPermissionOutcome
	var recordedBlocks []acp.ContentBlock

	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		n := turnCounter.Add(1)
		conn := a.peer()
		sid := params.SessionId

		if n == 1 {
			muOutcomes.Lock()
			recordedBlocks = slices.Clone(params.Prompt)
			muOutcomes.Unlock()

			// Wait briefly so the test can assert ErrSessionBusy on concurrent StartTurn!
			close(turn1GateReady)
			<-turn1GateRelease

			// 1. AgentThoughtChunk stream
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentThoughtText("Inspecting repository... "),
			})
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentThoughtText("preparing test run."),
			})

			// 2. First ToolCall (execute) + RequestPermission -> ApproveOnce
			rawExec := json.RawMessage(`{"command":"go test ./...","cwd":"` + strings.ReplaceAll(worktree, `\`, `\\`) + `","reason":"Run unit tests"}`)
			toolNameBash := "bash"
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_exec_1",
						Title:         "Run go test",
						Name:          &toolNameBash,
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusPending,
						RawInput:      rawExec,
					},
				},
			})

			permResp1, err := conn.RequestPermission(pCtx, acp.RequestPermissionRequest{
				SessionId: sid,
				ToolCall: acp.ToolCallUpdate{
					ToolCallId: "call_exec_1",
					Title:      acp.PatchSet("Run go test"),
					Kind:       acp.PatchSet(acp.ToolKindExecute),
					RawInput:   acp.PatchSet(rawExec),
				},
				Options: standardPermOptions(),
			})
			if err != nil {
				return acp.PromptResponse{}, err
			}
			muOutcomes.Lock()
			recordedOutcomes = append(recordedOutcomes, permResp1.Outcome)
			muOutcomes.Unlock()

			// ToolCallUpdate (completed with streaming text output via Patch[T])
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update: acp.SessionUpdate{
					ToolCallUpdate: &acp.SessionToolCallUpdate{
						SessionUpdate: "tool_call_update",
						ToolCallId:    "call_exec_1",
						Status:        acp.PatchSet(acp.ToolCallStatusCompleted),
						Content: acp.PatchSet([]acp.ToolCallContent{
							acp.ToolContent(acp.TextBlock("PASS: ok internal/adapter/acp\n")),
						}),
					},
				},
			})

			// 3. Second ToolCall (dangerous command) + RequestPermission -> DecisionDeny
			permResp2, err := conn.RequestPermission(pCtx, acp.RequestPermissionRequest{
				SessionId: sid,
				ToolCall: acp.ToolCallUpdate{
					ToolCallId: "call_exec_2",
					Title:      acp.PatchSet("Drop database"),
					Kind:       acp.PatchSet(acp.ToolKindExecute),
					RawInput:   acp.PatchSet(json.RawMessage(`{"command":"rm -rf /tmp/db"}`)),
				},
				Options: standardPermOptions(),
			})
			if err != nil {
				return acp.PromptResponse{}, err
			}
			muOutcomes.Lock()
			recordedOutcomes = append(recordedOutcomes, permResp2.Outcome)
			muOutcomes.Unlock()

			// 4. Third ToolCall (file edit) + ToolCallUpdate carrying ToolCallContentDiff!
			editPath := filepath.Join(worktree, "internal", "bar.go")
			lineNo := int64(2)
			toolNameEdit := "edit_file"
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_edit_1",
						Title:         "Edit internal/bar.go",
						Name:          &toolNameEdit,
						Kind:          acp.ToolKindEdit,
						Status:        acp.ToolCallStatusInProgress,
						Locations: []acp.ToolCallLocation{
							{Path: editPath, Line: &lineNo},
						},
					},
				},
			})

			oldSrc := "package bar\nfunc Old() int {\n\treturn 1\n}\n"
			newSrc := "package bar\nfunc Old() int {\n\treturn 2\n}\nfunc Extra() string {\n\treturn \"ok\"\n}\n"
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update: acp.SessionUpdate{
					ToolCallUpdate: &acp.SessionToolCallUpdate{
						SessionUpdate: "tool_call_update",
						ToolCallId:    "call_edit_1",
						Status:        acp.PatchSet(acp.ToolCallStatusCompleted),
						Content: acp.PatchSet([]acp.ToolCallContent{
							acp.ToolDiffContent(editPath, newSrc, oldSrc),
						}),
					},
				},
			})

			// 5. Plan update
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update: acp.UpdatePlan(
					acp.PlanEntry{Content: "Run tests", Priority: acp.PlanEntryPriorityHigh, Status: acp.PlanEntryStatusCompleted},
					acp.PlanEntry{Content: "Apply patch", Priority: acp.PlanEntryPriorityMedium, Status: acp.PlanEntryStatusInProgress},
					acp.PlanEntry{Content: "Summarize", Priority: acp.PlanEntryPriorityLow, Status: acp.PlanEntryStatusPending},
				),
			})

			// 6. AgentMessageChunk stream
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentMessageText("Updated bar.go "),
			})
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentMessageText("and verified tests."),
			})

			thought1 := int64(80)
			cached1 := int64(400)
			return acp.PromptResponse{
				StopReason: acp.StopReasonEndTurn,
				Usage: &acp.Usage{
					InputTokens:      1000,
					OutputTokens:     250,
					ThoughtTokens:    &thought1,
					CachedReadTokens: &cached1,
					TotalTokens:      1330,
				},
			}, nil
		}

		// Turn 2: verify cumulative Usage delta calculation across turns!
		_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
			SessionId: sid,
			Update:    acp.UpdateAgentMessageText("Second turn done."),
		})
		thought2 := int64(130)
		cached2 := int64(1000)
		return acp.PromptResponse{
			StopReason: acp.StopReasonEndTurn,
			Usage: &acp.Usage{
				InputTokens:      2400, // +1400 delta
				OutputTokens:     600,  // +350 delta
				ThoughtTokens:    &thought2, // +50 delta
				CachedReadTokens: &cached2,  // +600 delta
				TotalTokens:      3130,
			},
		}, nil
	}

	sink := newRecordingSink()
	gate := &funcApprovalGate{
		fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			if req.ToolCallID == "call_exec_1" {
				return protocol.ApprovalResolution{Decision: protocol.DecisionApproveOnce}, nil
			}
			return protocol.ApprovalResolution{Decision: protocol.DecisionDeny, Note: "unsafe command"}, nil
		},
	}

	d := NewOpenCodeDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-roundtrip",
		WorktreePath: worktree,
		Sink:         sink,
		Approvals:    gate,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	// Verify Initialize ClientCapabilities advertised Fs=false & Terminal=false.
	if agent.lastInitReq.ClientCapabilities.Fs.ReadTextFile ||
		agent.lastInitReq.ClientCapabilities.Fs.WriteTextFile ||
		agent.lastInitReq.ClientCapabilities.Terminal {
		t.Fatalf("expected Fs=false and Terminal=false in InitializeRequest, got %+v", agent.lastInitReq.ClientCapabilities)
	}

	caps := handle.Capabilities()
	if caps.CanSteer || !caps.CanFork || !caps.CanResume || !caps.SupportsModelSwitch || !caps.SupportsApprovals || !caps.SupportsCancel {
		t.Fatalf("unexpected negotiated capabilities: %+v", caps)
	}

	// Start Turn 1 with Resource + Image attachments.
	err = handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-1",
		Prompt: "Fix bar.go",
		Attachments: []protocol.ContextAttachment{
			{Kind: "range", Path: "sample.go", StartLine: 2, EndLine: 2},
			{Kind: "file", Path: "diagram.png"},
		},
	})
	if err != nil {
		t.Fatalf("Turn 1 StartTurn failed: %v", err)
	}

	<-turn1GateReady
	// Concurrent StartTurn while turn-1 is active MUST fail with ErrSessionBusy!
	busyErr := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-busy", Prompt: "overlap"})
	var rpcBusy *protocol.RPCError
	if !errors.As(busyErr, &rpcBusy) || rpcBusy.ErrorCode != protocol.ErrSessionBusy {
		t.Fatalf("expected ErrSessionBusy during active turn, got %v", busyErr)
	}
	close(turn1GateRelease)

	evs1 := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-1" {
				return true
			}
		}
		return false
	})

	// Verify prompt attachment blocks received by agent.
	muOutcomes.Lock()
	blocks := slices.Clone(recordedBlocks)
	outcomes := slices.Clone(recordedOutcomes)
	muOutcomes.Unlock()

	if len(blocks) != 3 {
		t.Fatalf("expected 3 content blocks (resource + image + text), got %d", len(blocks))
	}
	if blocks[0].Resource == nil || blocks[0].Resource.Resource.TextResourceContents == nil {
		t.Fatalf("expected block[0] to be EmbeddedContext ResourceBlock, got %+v", blocks[0])
	}
	if !strings.Contains(blocks[0].Resource.Resource.TextResourceContents.Text, "func Add") {
		t.Fatalf("expected line-sliced sample.go content in ResourceBlock, got %q", blocks[0].Resource.Resource.TextResourceContents.Text)
	}
	if blocks[1].Image == nil || blocks[1].Image.MimeType != "image/png" || blocks[1].Image.Data != base64.StdEncoding.EncodeToString(pngBytes) {
		t.Fatalf("expected block[1] to be base64 PNG ImageBlock, got %+v", blocks[1])
	}
	if blocks[2].Text == nil || blocks[2].Text.Text != "Fix bar.go" {
		t.Fatalf("expected block[2] prompt text, got %+v", blocks[2])
	}

	// Verify RequestPermission outcomes (ApproveOnce -> allow-once, Deny -> reject-once).
	if len(outcomes) != 2 {
		t.Fatalf("expected 2 permission outcomes, got %d", len(outcomes))
	}
	if outcomes[0].Selected == nil || outcomes[0].Selected.OptionId != "allow-once" {
		t.Fatalf("expected first outcome Selected('allow-once'), got %+v", outcomes[0])
	}
	if outcomes[1].Selected == nil || outcomes[1].Selected.OptionId != "reject-once" {
		t.Fatalf("expected second outcome Selected('reject-once'), got %+v", outcomes[1])
	}

	// Verify normalized canonical events from Turn 1!
	var (
		thoughtCompleted bool
		gotDiff          *protocol.DiffUpdatedPayload
		gotPlan          *protocol.PlanUpdatedPayload
		gotFinalMsg      string
		gotTurn1Done     *protocol.TurnCompletedPayload
		approvalReqs     int
		approvalRes      int
	)
	for _, ev := range evs1 {
		switch ev.typ {
		case protocol.EventThoughtDelta:
			p := ev.payload.(protocol.ThoughtDeltaPayload)
			if p.Completed {
				thoughtCompleted = true
			}
		case protocol.EventDiffUpdated:
			p := ev.payload.(protocol.DiffUpdatedPayload)
			gotDiff = &p
		case protocol.EventPlanUpdated:
			p := ev.payload.(protocol.PlanUpdatedPayload)
			gotPlan = &p
		case protocol.EventMessageCompleted:
			p := ev.payload.(protocol.MessageCompletedPayload)
			gotFinalMsg = p.Content
		case protocol.EventApprovalRequested:
			approvalReqs++
		case protocol.EventApprovalResolved:
			approvalRes++
		case protocol.EventTurnCompleted:
			p := ev.payload.(protocol.TurnCompletedPayload)
			gotTurn1Done = &p
		}
	}

	if !thoughtCompleted {
		t.Fatal("expected thought segment Completed=true flush when transitioning to ToolCall")
	}
	if approvalReqs != 2 || approvalRes != 2 {
		t.Fatalf("expected 2 approval.requested and 2 approval.resolved events, got %d and %d", approvalReqs, approvalRes)
	}
	if gotDiff == nil || !strings.Contains(gotDiff.Patch, "diff --git a/internal/bar.go b/internal/bar.go") {
		t.Fatalf("expected unified git diff for internal/bar.go, got %+v", gotDiff)
	}
	if gotDiff.TotalAdditions != 4 || gotDiff.TotalDeletions != 1 {
		t.Fatalf("expected TotalAdditions=4 TotalDeletions=1, got +%d -%d\nPatch:\n%s", gotDiff.TotalAdditions, gotDiff.TotalDeletions, gotDiff.Patch)
	}
	if gotPlan == nil || len(gotPlan.Steps) != 3 || gotPlan.Steps[0].Status != "done" || gotPlan.Steps[1].Status != "in_progress" || gotPlan.Steps[2].Status != "pending" {
		t.Fatalf("unexpected plan steps: %+v", gotPlan)
	}
	if gotFinalMsg != "Updated bar.go and verified tests." {
		t.Fatalf("unexpected completed message content: %q", gotFinalMsg)
	}
	if gotTurn1Done == nil || gotTurn1Done.StopReason != "end_turn" || gotTurn1Done.Usage == nil {
		t.Fatalf("missing Turn 1 completion or usage: %+v", gotTurn1Done)
	}
	if *gotTurn1Done.Usage != (protocol.TokenUsage{
		InputTokens:     1000,
		OutputTokens:    250,
		ReasoningTokens: 80,
		CachedTokens:    400,
	}) {
		t.Fatalf("unexpected Turn 1 usage: %+v", *gotTurn1Done.Usage)
	}

	// --- Turn 2: Verify cumulative Usage delta calculation ---
	sink.reset()
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-2",
		Prompt: "Follow up",
	}); err != nil {
		t.Fatalf("Turn 2 StartTurn failed: %v", err)
	}

	evs2 := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-2" {
				return true
			}
		}
		return false
	})

	var gotTurn2Done *protocol.TurnCompletedPayload
	for _, ev := range evs2 {
		if ev.typ == protocol.EventTurnCompleted {
			p := ev.payload.(protocol.TurnCompletedPayload)
			gotTurn2Done = &p
		}
	}
	if gotTurn2Done == nil || gotTurn2Done.Usage == nil {
		t.Fatalf("missing Turn 2 completion usage: %+v", gotTurn2Done)
	}
	wantDelta := protocol.TokenUsage{
		InputTokens:     1400,
		OutputTokens:    350,
		ReasoningTokens: 50,
		CachedTokens:    600,
	}
	if *gotTurn2Done.Usage != wantDelta {
		t.Fatalf("expected Turn 2 per-turn delta usage %+v, got %+v", wantDelta, *gotTurn2Done.Usage)
	}
}

// --- 4. SetModel, SetAccessMode(AccessPlan/AccessAutoEdit), SteerTurn, & CancelTurn in RequestPermission ---

func TestSetModelSetAccessModeSteerAndCancelInPermission(t *testing.T) {
	ctx := context.Background()
	worktree := t.TempDir()

	agent := newMockACPAgent()
	sink := newRecordingSink()

	permBlocked := make(chan struct{})
	permCtxDone := make(chan error, 1)

	gate := &funcApprovalGate{
		fn: func(reqCtx context.Context, _ protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			select {
			case <-permBlocked:
			default:
				close(permBlocked)
			}
			<-reqCtx.Done()
			permCtxDone <- reqCtx.Err()
			return protocol.ApprovalResolution{}, reqCtx.Err()
		},
	}

	d := NewOpenCodeDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-controls",
		WorktreePath: worktree,
		Sink:         sink,
		Approvals:    gate,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	// 4A: SteerTurn returns ErrCapabilityUnsupported.
	steerErr := handle.SteerTurn(ctx, adapter.SteerRequest{
		TurnID:      "t1",
		Instruction: "change direction",
	})
	var rpcSteer *protocol.RPCError
	if !errors.As(steerErr, &rpcSteer) || rpcSteer.ErrorCode != protocol.ErrCapabilityUnsupported || rpcSteer.Code != protocol.CodeCapabilityUnsupported {
		t.Fatalf("expected ErrCapabilityUnsupported from SteerTurn, got %v", steerErr)
	}

	// 4B: SetModel updates upstream ConfigOption and emits EventSessionUpdated.
	if err := handle.SetModel(ctx, "openai/gpt-5.3-codex"); err != nil {
		t.Fatalf("SetModel failed: %v", err)
	}
	agent.mu.Lock()
	gotModel := agent.currentModel
	agent.mu.Unlock()
	if gotModel != "openai/gpt-5.3-codex" {
		t.Fatalf("expected agent currentModel 'openai/gpt-5.3-codex', got %q", gotModel)
	}

	// 4C: SetAccessMode(AccessPlan) switches upstream mode="plan" and auto-rejects mutating permissions!
	if err := handle.SetAccessMode(ctx, protocol.AccessPlan); err != nil {
		t.Fatalf("SetAccessMode(AccessPlan) failed: %v", err)
	}
	agent.mu.Lock()
	gotMode := agent.currentMode
	agent.mu.Unlock()
	if gotMode != "plan" {
		t.Fatalf("expected upstream mode 'plan', got %q", gotMode)
	}

	var planPermOutcome acp.RequestPermissionOutcome
	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		resp, err := a.peer().RequestPermission(pCtx, acp.RequestPermissionRequest{
			SessionId: params.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "plan_mut_1",
				Title:      acp.PatchSet("Write file in plan mode"),
				Kind:       acp.PatchSet(acp.ToolKindEdit),
			},
			Options: standardPermOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		planPermOutcome = resp.Outcome
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	sink.reset()
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-plan", Prompt: "plan task"}); err != nil {
		t.Fatalf("StartTurn(turn-plan) failed: %v", err)
	}
	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-plan" {
				return true
			}
		}
		return false
	})
	if planPermOutcome.Selected == nil || planPermOutcome.Selected.OptionId != "reject-once" {
		t.Fatalf("expected AccessPlan to reject mutating edit with 'reject-once', got %+v", planPermOutcome)
	}
	if gate.calls.Load() != 0 {
		t.Fatalf("expected ApprovalGate not to be invoked in AccessPlan, got %d calls", gate.calls.Load())
	}

	// 4D: SetAccessMode(AccessAutoEdit) switches upstream mode back to "build" and auto-approves in-worktree edits!
	if err := handle.SetAccessMode(ctx, protocol.AccessAutoEdit); err != nil {
		t.Fatalf("SetAccessMode(AccessAutoEdit) failed: %v", err)
	}
	agent.mu.Lock()
	gotModeAfterAutoEdit := agent.currentMode
	agent.mu.Unlock()
	if gotModeAfterAutoEdit != "build" {
		t.Fatalf("expected upstream mode to return to 'build', got %q", gotModeAfterAutoEdit)
	}

	var autoEditOutcome acp.RequestPermissionOutcome
	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		inWorktreeFile := filepath.Join(worktree, "pkg", "ok.go")
		resp, err := a.peer().RequestPermission(pCtx, acp.RequestPermissionRequest{
			SessionId: params.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "auto_edit_1",
				Title:      acp.PatchSet("Edit pkg/ok.go"),
				Kind:       acp.PatchSet(acp.ToolKindEdit),
				Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: inWorktreeFile}}),
			},
			Options: standardPermOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		autoEditOutcome = resp.Outcome
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	sink.reset()
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-autoedit", Prompt: "edit ok.go"}); err != nil {
		t.Fatalf("StartTurn(turn-autoedit) failed: %v", err)
	}
	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-autoedit" {
				return true
			}
		}
		return false
	})
	if autoEditOutcome.Selected == nil || autoEditOutcome.Selected.OptionId != "allow-once" {
		t.Fatalf("expected AccessAutoEdit to auto-approve workspace edit, got %+v", autoEditOutcome)
	}
	if gate.calls.Load() != 0 {
		t.Fatalf("expected ApprovalGate not to be called for in-worktree edit under AccessAutoEdit")
	}

	// 4E: Switch to AccessAsk, block inside RequestPermission, and invoke CancelTurn!
	if err := handle.SetAccessMode(ctx, protocol.AccessAsk); err != nil {
		t.Fatalf("SetAccessMode(AccessAsk) failed: %v", err)
	}

	cancelPermOutcomeCh := make(chan acp.RequestPermissionOutcome, 1)
	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		// Use a background context for the agent's outbound RequestPermission call so we prove
		// our client adapter explicitly returns Outcome=Cancelled (not merely peer disconnect!).
		permResp, err := a.peer().RequestPermission(context.Background(), acp.RequestPermissionRequest{
			SessionId: params.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "blocking_cmd_1",
				Title:      acp.PatchSet("Long command awaiting approval"),
				Kind:       acp.PatchSet(acp.ToolKindExecute),
				RawInput:   acp.PatchSet(json.RawMessage(`{"command":"go test -race ./..."}`)),
			},
			Options: standardPermOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		cancelPermOutcomeCh <- permResp.Outcome
		// Wait for session/cancel notification to cancel pCtx (AgentSideConnection cancels pCtx on session/cancel).
		<-pCtx.Done()
		return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
	}

	sink.reset()
	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-cancel",
		Prompt: "run gated command",
	}); err != nil {
		t.Fatalf("StartTurn(turn-cancel) failed: %v", err)
	}

	// Wait until ApprovalGate is actively blocked on RequestPermission.
	select {
	case <-permBlocked:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for RequestPermission to block in ApprovalGate")
	}

	cancelCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := handle.CancelTurn(cancelCtx, "turn-cancel"); err != nil {
		t.Fatalf("CancelTurn failed: %v", err)
	}

	// Verify ApprovalGate wait context was cancelled.
	select {
	case gateErr := <-permCtxDone:
		if !errors.Is(gateErr, context.Canceled) {
			t.Fatalf("expected context.Canceled in ApprovalGate, got %v", gateErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ApprovalGate wait context was not cancelled by CancelTurn")
	}

	// Verify ACP agent received `cancelled` permission outcome per ACP v1.32.0 spec!
	select {
	case outcome := <-cancelPermOutcomeCh:
		if outcome.Cancelled == nil {
			t.Fatalf("expected RequestPermissionOutcome.Cancelled != nil on CancelTurn, got %+v", outcome)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not receive RequestPermissionResponse after CancelTurn")
	}

	agent.mu.Lock()
	cancels := agent.cancelCalls
	agent.mu.Unlock()
	if cancels == 0 {
		t.Fatal("expected session/cancel notification to reach ACP agent")
	}

	evsCancel := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-cancel" {
				return true
			}
		}
		return false
	})
	var cancelStopReason string
	for _, ev := range evsCancel {
		if ev.typ == protocol.EventTurnCompleted {
			cancelStopReason = ev.payload.(protocol.TurnCompletedPayload).StopReason
		}
	}
	if cancelStopReason != "cancelled" {
		t.Fatalf("expected EventTurnCompleted StopReason='cancelled', got %q", cancelStopReason)
	}
}

// --- 5. Session Resumption Priority & LoadSession Historical Replay Suppression ---

func TestSessionResumptionResumeVsLoadReplaySuppression(t *testing.T) {
	ctx := context.Background()

	t.Run("PreferResumeSessionWhenSupported", func(t *testing.T) {
		agent := newMockACPAgent()
		agent.enableResume = true
		agent.enableLoadSession = true

		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-resume",
			ResumeToken:  "ses_existing_42",
			WorktreePath: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("StartSession(resume) failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		if got := handle.(adapter.ResumeTokenProvider).ResumeToken(); got != "ses_existing_42" {
			t.Fatalf("expected ResumeToken 'ses_existing_42', got %q", got)
		}
		if agent.resumeCalls != 1 || agent.loadCalls != 0 || agent.newCalls != 0 {
			t.Fatalf("expected ResumeSession=1 LoadSession=0 NewSession=0, got resume=%d load=%d new=%d",
				agent.resumeCalls, agent.loadCalls, agent.newCalls)
		}
	})

	t.Run("FallbackToLoadSessionSuppressingReplayChunks", func(t *testing.T) {
		agent := newMockACPAgent()
		agent.enableResume = false
		agent.enableLoadSession = true

		sink := newRecordingSink()
		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-load",
			ResumeToken:  "ses_load_99",
			WorktreePath: t.TempDir(),
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession(load) failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		if agent.loadCalls != 1 || agent.resumeCalls != 0 || agent.newCalls != 0 {
			t.Fatalf("expected LoadSession=1 ResumeSession=0 NewSession=0, got load=%d resume=%d new=%d",
				agent.loadCalls, agent.resumeCalls, agent.newCalls)
		}

		// Historical message chunks streamed during LoadSession MUST NOT be emitted to Sink!
		for _, ev := range sink.snapshot() {
			if ev.typ == protocol.EventMessageDelta || ev.typ == protocol.EventMessageCompleted {
				t.Fatalf("historical replay event %s leaked during LoadSession: %+v", ev.typ, ev.payload)
			}
		}

		// Subsequent live turn after LoadSession MUST stream normally!
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-after-load", Prompt: "hello"}); err != nil {
			t.Fatalf("StartTurn after LoadSession failed: %v", err)
		}
		evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, e := range evs {
				if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-after-load" {
					return true
				}
			}
			return false
		})
		var gotLiveMsg bool
		for _, ev := range evs {
			if ev.typ == protocol.EventMessageDelta {
				gotLiveMsg = true
			}
		}
		if !gotLiveMsg {
			t.Fatal("expected live EventMessageDelta after LoadSession completed")
		}
	})
}

func standardPermOptions() []acp.PermissionOption {
	return []acp.PermissionOption{
		{
			OptionId: "allow-once",
			Name:     "Allow once",
			Kind:     acp.PermissionOptionKindAllowOnce,
		},
		{
			OptionId: "allow-always",
			Name:     "Always allow",
			Kind:     acp.PermissionOptionKindAllowAlways,
		},
		{
			OptionId: "reject-once",
			Name:     "Reject",
			Kind:     acp.PermissionOptionKindRejectOnce,
		},
	}
}

func TestACPRequestPermissionMultiPathBoundaryEscalation(t *testing.T) {
	ctx := context.Background()
	parentDir := t.TempDir()
	worktree := filepath.Join(parentDir, "repo")
	if err := os.MkdirAll(filepath.Join(worktree, "pkg"), 0o755); err != nil {
		t.Fatalf("mkdir worktree: %v", err)
	}
	insideFile := filepath.Join(worktree, "pkg", "safe.go")
	outsideFile := filepath.Join(parentDir, "outside.go")
	secretFile := filepath.Join(worktree, ".env")

	agent := newMockACPAgent()
	sink := newRecordingSink()

	var (
		muReqs       sync.Mutex
		capturedReqs []protocol.ApprovalRequest
	)
	gate := &funcApprovalGate{
		fn: func(_ context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
			muReqs.Lock()
			capturedReqs = append(capturedReqs, req)
			muReqs.Unlock()
			return protocol.ApprovalResolution{
				ApprovalID: req.ApprovalID,
				SessionID:  req.SessionID,
				Decision:   protocol.DecisionDeny,
				Note:       "escalated",
			}, nil
		},
	}

	d := NewOpenCodeDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-multipath",
		WorktreePath: worktree,
		AccessMode:   protocol.AccessAutoEdit,
		Sink:         sink,
		Approvals:    gate,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	var (
		mixedOutcome  acp.RequestPermissionOutcome
		secretOutcome acp.RequestPermissionOutcome
	)
	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		// 1. Multi-path edit where first path is inside worktree and second path is outside.
		resp1, err := a.peer().RequestPermission(pCtx, acp.RequestPermissionRequest{
			SessionId: params.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "edit_mixed_1",
				Title:      acp.PatchSet("Edit safe.go and outside.go"),
				Kind:       acp.PatchSet(acp.ToolKindEdit),
				Locations: acp.PatchSet([]acp.ToolCallLocation{
					{Path: insideFile},
					{Path: outsideFile},
				}),
			},
			Options: standardPermOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		mixedOutcome = resp1.Outcome

		// 2. Multi-path edit where first path is safe.go and second path is .env inside worktree.
		resp2, err := a.peer().RequestPermission(pCtx, acp.RequestPermissionRequest{
			SessionId: params.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "edit_secret_2",
				Title:      acp.PatchSet("Edit safe.go and .env"),
				Kind:       acp.PatchSet(acp.ToolKindEdit),
				Locations: acp.PatchSet([]acp.ToolCallLocation{
					{Path: insideFile},
					{Path: secretFile},
				}),
			},
			Options: standardPermOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		secretOutcome = resp2.Outcome
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-mp", Prompt: "multi-path edit"}); err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}
	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-mp" {
				return true
			}
		}
		return false
	})

	muReqs.Lock()
	gotReqs := slices.Clone(capturedReqs)
	muReqs.Unlock()

	if len(gotReqs) != 2 {
		t.Fatalf("expected both mixed-outside and secret multi-path edits to hit ApprovalGate, got %d requests", len(gotReqs))
	}
	if !slices.Equal(gotReqs[0].FilePaths, []string{insideFile, outsideFile}) {
		t.Fatalf("expected all paths forwarded on mixed edit, got FilePath=%q FilePaths=%v", gotReqs[0].FilePath, gotReqs[0].FilePaths)
	}
	if got := protocol.ClassifyApprovalBoundary(gotReqs[0], worktree); got != protocol.BoundaryOutsideWorkspace {
		t.Fatalf("mixed edit boundary = %q, want %q", got, protocol.BoundaryOutsideWorkspace)
	}
	if mixedOutcome.Selected == nil || mixedOutcome.Selected.OptionId != "reject-once" {
		t.Fatalf("expected mixed edit denied via gate, got %+v", mixedOutcome)
	}

	if !slices.Equal(gotReqs[1].FilePaths, []string{insideFile, secretFile}) {
		t.Fatalf("expected all paths forwarded on secret edit, got FilePath=%q FilePaths=%v", gotReqs[1].FilePath, gotReqs[1].FilePaths)
	}
	if got := protocol.ClassifyApprovalBoundary(gotReqs[1], worktree); got != protocol.BoundarySecrets {
		t.Fatalf("secret edit boundary = %q, want %q", got, protocol.BoundarySecrets)
	}
	if secretOutcome.Selected == nil || secretOutcome.Selected.OptionId != "reject-once" {
		t.Fatalf("expected secret edit denied via gate, got %+v", secretOutcome)
	}
}

// --- 6. Native ACP Session Forking (Handshake StartForkedSession + Live SessionForker) ---

func TestNativeHandshakeForkBothProfilesAndAntigravityCompliance(t *testing.T) {
	ctx := context.Background()

	t.Run("OpenCodeAndAntigravityHandshakeFork", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			newDriver   func() adapter.Driver
			useStarter  bool
			wantKind    protocol.HarnessKind
			wantArgsFor func(cwd string) []string
		}{
			{
				name:        "OpenCode_StartForkedSession",
				newDriver:   func() adapter.Driver { return NewOpenCodeDriver("") },
				useStarter:  true,
				wantKind:    protocol.HarnessOpenCode,
				wantArgsFor: func(cwd string) []string { return []string{"acp", "--cwd", cwd} },
			},
			{
				name:        "OpenCode_StartSessionWithForkToken",
				newDriver:   func() adapter.Driver { return NewOpenCodeDriver("") },
				useStarter:  false,
				wantKind:    protocol.HarnessOpenCode,
				wantArgsFor: func(cwd string) []string { return []string{"acp", "--cwd", cwd} },
			},
			{
				name:        "Antigravity_StartForkedSession",
				newDriver:   func() adapter.Driver { return NewAntigravityDriver("") },
				useStarter:  true,
				wantKind:    protocol.HarnessAntigravity,
				wantArgsFor: func(string) []string { return adapter.AntigravityACPArgs() },
			},
			{
				name:        "Antigravity_StartSessionWithForkToken",
				newDriver:   func() adapter.Driver { return NewAntigravityDriver("") },
				useStarter:  false,
				wantKind:    protocol.HarnessAntigravity,
				wantArgsFor: func(string) []string { return adapter.AntigravityACPArgs() },
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				worktree := t.TempDir()
				agent := newMockACPAgent()
				agent.forkReturnID = "ses_fork_child_" + tc.name
				sink := newRecordingSink()

				drv := tc.newDriver()
				impl := drv.(*Driver)
				var gotArgs []string
				impl.testSpawnAttempted = func(_ string, args []string) {
					gotArgs = slices.Clone(args)
				}
				impl.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
					return newPipeTransport(agent), nil
				}

				cfg := adapter.SessionConfig{
					SessionID:       "sess-child-" + tc.name,
					ForkSourceToken: "ses_parent_src",
					WorktreePath:    worktree,
					Sink:            sink,
				}

				var (
					handle adapter.SessionHandle
					err    error
				)
				if tc.useStarter {
					starter, ok := drv.(adapter.SessionForkStarter)
					if !ok {
						t.Fatalf("driver %T must implement adapter.SessionForkStarter", drv)
					}
					handle, err = starter.StartForkedSession(ctx, cfg)
				} else {
					handle, err = drv.StartSession(ctx, cfg)
				}
				if err != nil {
					t.Fatalf("handshake fork failed: %v", err)
				}
				defer func() { _ = handle.Close() }()

				if handle.Kind() != tc.wantKind {
					t.Fatalf("expected kind %q, got %q", tc.wantKind, handle.Kind())
				}
				wantArgs := tc.wantArgsFor(worktree)
				if !slices.Equal(gotArgs, wantArgs) {
					t.Fatalf("expected spawn args %v, got %v", wantArgs, gotArgs)
				}

				agent.mu.Lock()
				forkCalls := agent.forkCalls
				newCalls := agent.newCalls
				resumeCalls := agent.resumeCalls
				loadCalls := agent.loadCalls
				lastForkReq := agent.lastForkReq
				agent.mu.Unlock()

				if forkCalls != 1 || newCalls != 0 || resumeCalls != 0 || loadCalls != 0 {
					t.Fatalf("expected fork=1 new=0 resume=0 load=0, got fork=%d new=%d resume=%d load=%d",
						forkCalls, newCalls, resumeCalls, loadCalls)
				}
				if lastForkReq.SessionId != "ses_parent_src" {
					t.Fatalf("expected fork source SessionId 'ses_parent_src', got %q", lastForkReq.SessionId)
				}
				if lastForkReq.Cwd != worktree {
					t.Fatalf("expected fork Cwd %q, got %q", worktree, lastForkReq.Cwd)
				}
				if gotToken := handle.(adapter.ResumeTokenProvider).ResumeToken(); gotToken != agent.forkReturnID {
					t.Fatalf("expected child ResumeToken %q, got %q", agent.forkReturnID, gotToken)
				}

				// Verify child handle runs turns against the newly forked SessionId.
				if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-fork-1", Prompt: "hello child"}); err != nil {
					t.Fatalf("StartTurn on forked child failed: %v", err)
				}
				sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
					for _, e := range evs {
						if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-fork-1" {
							return true
						}
					}
					return false
				})
				agent.mu.Lock()
				promptSID := agent.lastPromptReq.SessionId
				agent.mu.Unlock()
				if string(promptSID) != agent.forkReturnID {
					t.Fatalf("expected child Prompt SessionId %q, got %q", agent.forkReturnID, promptSID)
				}
			})
		}
	})

	t.Run("AntigravityStartForkedSessionBlocksForbiddenArgsBeforeSpawn", func(t *testing.T) {
		printBlockedCases := [][]string{
			{"-p", "fork prompt"},
			{"--print", "fork prompt"},
			{"-p=bad"},
			{"--print=bad"},
			{"acp", "--stdio", "--disable-telemetry", "-p"},
			{"acp", "--stdio", "--disable-telemetry", "--print"},
		}
		for _, badArgs := range printBlockedCases {
			spawned := false
			d := NewAntigravityDriver(os.Args[0]).(*Driver)
			d.testArgsOverride = badArgs
			d.testSpawnAttempted = func(string, []string) { spawned = true }
			d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
				spawned = true
				return nil, errors.New("unreachable: transport must never be invoked on policy violation")
			}

			_, err := d.StartForkedSession(ctx, adapter.SessionConfig{
				SessionID:       "sess-agy-fork-blocked",
				ForkSourceToken: "ses_parent_1",
				WorktreePath:    t.TempDir(),
			})
			if err == nil {
				t.Fatalf("expected policy violation for Antigravity StartForkedSession args %v, got nil", badArgs)
			}
			if spawned {
				t.Fatalf("SECURITY VIOLATION: spawn attempted on StartForkedSession for forbidden args %v", badArgs)
			}
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) ||
				rpcErr.Code != protocol.CodePolicyViolation ||
				rpcErr.ErrorCode != protocol.ErrAntigravityPrintBlocked {
				t.Fatalf("expected CodePolicyViolation/ErrAntigravityPrintBlocked for %v, got %v", badArgs, err)
			}
		}

		missingTelemetryCases := [][]string{
			{},
			{"acp", "--stdio"},
			{"chat", "--disable-telemetry"},
		}
		for _, badArgs := range missingTelemetryCases {
			spawned := false
			d := NewAntigravityDriver(os.Args[0]).(*Driver)
			d.testArgsOverride = badArgs
			d.testSpawnAttempted = func(string, []string) { spawned = true }

			_, err := d.StartForkedSession(ctx, adapter.SessionConfig{
				SessionID:       "sess-agy-fork-missing-telemetry",
				ForkSourceToken: "ses_parent_1",
				WorktreePath:    t.TempDir(),
			})
			if err == nil {
				t.Fatalf("expected policy violation for non-compliant StartForkedSession args %v", badArgs)
			}
			if spawned {
				t.Fatalf("spawn attempted on StartForkedSession despite non-compliant args %v", badArgs)
			}
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodePolicyViolation {
				t.Fatalf("expected CodePolicyViolation for %v, got %v", badArgs, err)
			}
		}
	})

	t.Run("RealSubprocessStartForkedSessionBothProfiles", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			mode   string
			driver adapter.Driver
		}{
			{
				name:   "AntigravitySubprocessFork",
				mode:   "agy",
				driver: NewAntigravityDriver(os.Args[0]),
			},
			{
				name:   "OpenCodeSubprocessFork",
				mode:   "opencode",
				driver: NewOpenCodeDriver(os.Args[0]),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				worktree := t.TempDir()
				sink := newRecordingSink()
				starter := tc.driver.(adapter.SessionForkStarter)

				handle, err := starter.StartForkedSession(ctx, adapter.SessionConfig{
					SessionID:       "sess-subfork-" + tc.mode,
					ForkSourceToken: "ses_parent_subproc",
					WorktreePath:    worktree,
					ExtraEnv: map[string]string{
						helperEnvKey:  "1",
						helperModeKey: tc.mode,
						helperCwdKey:  worktree,
					},
					Sink: sink,
				})
				if err != nil {
					t.Fatalf("StartForkedSession subprocess failed: %v", err)
				}
				defer func() { _ = handle.Close() }()

				if got := handle.(adapter.ResumeTokenProvider).ResumeToken(); got != "ses_fork_1" {
					t.Fatalf("expected forked subprocess ResumeToken 'ses_fork_1', got %q", got)
				}
				if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-subfork-1", Prompt: "ping fork"}); err != nil {
					t.Fatalf("StartTurn on subprocess fork failed: %v", err)
				}
				sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
					for _, e := range evs {
						if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-subfork-1" {
							return true
						}
					}
					return false
				})
			})
		}
	})
}

func TestHandshakeForkWithoutResumeOrLoadAppliesModelPlanAndSuppressesReplay(t *testing.T) {
	ctx := context.Background()
	worktree := t.TempDir()

	agent := newMockACPAgent()
	agent.enableFork = true
	agent.enableResume = false
	agent.enableLoadSession = false
	agent.forkEmitReplay = true
	agent.forkReturnID = "ses_fork_only_42"

	sink := newRecordingSink()
	d := NewOpenCodeDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	handle, err := d.StartForkedSession(ctx, adapter.SessionConfig{
		SessionID:       "sess-fork-only",
		ForkSourceToken: "ses_parent_offline",
		WorktreePath:    worktree,
		Model:           "openai/gpt-5.3-codex",
		AccessMode:      protocol.AccessPlan,
		Sink:            sink,
	})
	if err != nil {
		t.Fatalf("StartForkedSession failed when Fork!=nil and Resume==nil && !LoadSession: %v", err)
	}
	defer func() { _ = handle.Close() }()

	if got := handle.(adapter.ResumeTokenProvider).ResumeToken(); got != "ses_fork_only_42" {
		t.Fatalf("expected ResumeToken 'ses_fork_only_42', got %q", got)
	}

	caps := handle.Capabilities()
	if !caps.CanFork || caps.CanResume {
		t.Fatalf("expected CanFork=true CanResume=false, got %+v", caps)
	}

	agent.mu.Lock()
	forkCalls := agent.forkCalls
	newCalls := agent.newCalls
	resumeCalls := agent.resumeCalls
	loadCalls := agent.loadCalls
	configCalls := slices.Clone(agent.configCalls)
	currModel := agent.currentModel
	currMode := agent.currentMode
	agent.mu.Unlock()

	if forkCalls != 1 || newCalls != 0 || resumeCalls != 0 || loadCalls != 0 {
		t.Fatalf("expected fork=1 new=0 resume=0 load=0, got fork=%d new=%d resume=%d load=%d",
			forkCalls, newCalls, resumeCalls, loadCalls)
	}
	if currModel != "openai/gpt-5.3-codex" || currMode != "plan" {
		t.Fatalf("expected initial Model='openai/gpt-5.3-codex' and Mode='plan', got model=%q mode=%q", currModel, currMode)
	}
	if len(configCalls) != 2 {
		t.Fatalf("expected 2 initial SetSessionConfigOption calls (model + plan), got %d: %+v", len(configCalls), configCalls)
	}
	for _, cc := range configCalls {
		if cc.SessionId != "ses_fork_only_42" {
			t.Fatalf("expected SetSessionConfigOption to target forked SessionId 'ses_fork_only_42', got %+v", cc)
		}
	}

	// Verify stray replay notifications during UnstableForkSession were suppressed!
	if leaked := sink.snapshot(); len(leaked) != 0 {
		t.Fatalf("expected zero replay events leaked during session/fork, got %d: %+v", len(leaked), summarizeEvents(leaked))
	}

	// Verify metadata update during suppressed replay still updated internal title.
	sh := handle.(*sessionHandle)
	sh.mu.Lock()
	gotTitle := sh.title
	suppressAfter := sh.suppressReplay
	sh.mu.Unlock()
	if gotTitle != "Forked Session Title" {
		t.Fatalf("expected title 'Forked Session Title' from suppressed replay metadata, got %q", gotTitle)
	}
	if suppressAfter {
		t.Fatal("suppressReplay must be cleared immediately after UnstableForkSession")
	}

	// Verify subsequent live turn on the forked child streams normally against the forked SessionId.
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-after-fork", Prompt: "continue on fork"}); err != nil {
		t.Fatalf("StartTurn after fork failed: %v", err)
	}
	evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-after-fork" {
				return true
			}
		}
		return false
	})
	var gotDelta bool
	for _, ev := range evs {
		if ev.typ == protocol.EventMessageDelta {
			gotDelta = true
		}
	}
	if !gotDelta {
		t.Fatal("expected live EventMessageDelta on forked child after handshake")
	}
	agent.mu.Lock()
	promptSID := agent.lastPromptReq.SessionId
	agent.mu.Unlock()
	if promptSID != "ses_fork_only_42" {
		t.Fatalf("expected prompt SessionId 'ses_fork_only_42', got %q", promptSID)
	}
}

func TestNativeForkValidationCapabilityAndUpstreamErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("MutualExclusionAndEmptyForkToken", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			useStarter bool
			cfg        adapter.SessionConfig
		}{
			{
				name:       "StartSession_BothResumeAndFork",
				useStarter: false,
				cfg: adapter.SessionConfig{
					SessionID:       "sess-both-1",
					ResumeToken:     "ses_r",
					ForkSourceToken: "ses_f",
					WorktreePath:    t.TempDir(),
				},
			},
			{
				name:       "StartForkedSession_BothResumeAndFork",
				useStarter: true,
				cfg: adapter.SessionConfig{
					SessionID:       "sess-both-2",
					ResumeToken:     "ses_r",
					ForkSourceToken: "ses_f",
					WorktreePath:    t.TempDir(),
				},
			},
			{
				name:       "StartForkedSession_EmptyForkToken",
				useStarter: true,
				cfg: adapter.SessionConfig{
					SessionID:       "sess-empty-1",
					ForkSourceToken: "",
					WorktreePath:    t.TempDir(),
				},
			},
			{
				name:       "StartForkedSession_WhitespaceForkToken",
				useStarter: true,
				cfg: adapter.SessionConfig{
					SessionID:       "sess-empty-2",
					ForkSourceToken: "   \t ",
					WorktreePath:    t.TempDir(),
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				spawned := false
				d := NewOpenCodeDriver("").(*Driver)
				d.testSpawnAttempted = func(string, []string) { spawned = true }
				d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
					spawned = true
					return nil, errors.New("should not spawn on invalid token config")
				}

				var err error
				if tc.useStarter {
					_, err = d.StartForkedSession(ctx, tc.cfg)
				} else {
					_, err = d.StartSession(ctx, tc.cfg)
				}
				if err == nil {
					t.Fatalf("expected ErrInvalidParams for %s, got nil", tc.name)
				}
				if spawned {
					t.Fatalf("transport must not be spawned on invalid token config (%s)", tc.name)
				}
				var rpcErr *protocol.RPCError
				if !errors.As(err, &rpcErr) ||
					rpcErr.Code != protocol.CodeInvalidParams ||
					rpcErr.ErrorCode != protocol.ErrInvalidParams {
					t.Fatalf("expected CodeInvalidParams/ErrInvalidParams for %s, got %v", tc.name, err)
				}
			})
		}
	})

	t.Run("UnsupportedForkCapability", func(t *testing.T) {
		agent := newMockACPAgent()
		agent.enableFork = false

		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		// Handshake StartForkedSession fails with CodeCapabilityUnsupported/ErrCapabilityUnsupported.
		_, err := d.StartForkedSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-no-fork-1",
			ForkSourceToken: "ses_parent_1",
			WorktreePath:    t.TempDir(),
		})
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) ||
			rpcErr.Code != protocol.CodeCapabilityUnsupported ||
			rpcErr.ErrorCode != protocol.ErrCapabilityUnsupported {
			t.Fatalf("expected CodeCapabilityUnsupported/ErrCapabilityUnsupported on handshake fork, got %v", err)
		}

		// Handshake StartSession(ForkSourceToken) also fails with CodeCapabilityUnsupported/ErrCapabilityUnsupported.
		_, err = d.StartSession(ctx, adapter.SessionConfig{
			SessionID:       "sess-no-fork-2",
			ForkSourceToken: "ses_parent_1",
			WorktreePath:    t.TempDir(),
		})
		rpcErr = nil
		if !errors.As(err, &rpcErr) ||
			rpcErr.Code != protocol.CodeCapabilityUnsupported ||
			rpcErr.ErrorCode != protocol.ErrCapabilityUnsupported {
			t.Fatalf("expected CodeCapabilityUnsupported/ErrCapabilityUnsupported on StartSession(ForkSourceToken), got %v", err)
		}

		agent.mu.Lock()
		if agent.forkCalls != 0 || agent.newCalls != 0 {
			t.Fatalf("expected forkCalls=0 newCalls=0 when fork capability absent, got fork=%d new=%d",
				agent.forkCalls, agent.newCalls)
		}
		agent.mu.Unlock()

		// Live ForkSession on an active handle without Fork capability also fails cleanly.
		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-live-no-fork",
			WorktreePath: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		if handle.Capabilities().CanFork {
			t.Fatalf("expected CanFork=false when agent does not advertise Fork capability")
		}
		_, err = handle.(adapter.SessionForker).ForkSession(ctx, t.TempDir())
		rpcErr = nil
		if !errors.As(err, &rpcErr) ||
			rpcErr.Code != protocol.CodeCapabilityUnsupported ||
			rpcErr.ErrorCode != protocol.ErrCapabilityUnsupported {
			t.Fatalf("expected CodeCapabilityUnsupported/ErrCapabilityUnsupported on live ForkSession, got %v", err)
		}
		agent.mu.Lock()
		forkCalls := agent.forkCalls
		agent.mu.Unlock()
		if forkCalls != 0 {
			t.Fatalf("expected zero session/fork RPCs when capability is unsupported, got %d", forkCalls)
		}
	})

	t.Run("EmptyOrIdenticalSessionIDAndUpstreamError", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			returnID    string
			forkErr     error
			wantCode    int
			wantErrCode protocol.ErrorCode
		}{
			{
				name:        "EmptySessionID",
				returnID:    "",
				wantCode:    protocol.CodeInternalError,
				wantErrCode: protocol.ErrInternal,
			},
			{
				name:        "WhitespaceSessionID",
				returnID:    "   ",
				wantCode:    protocol.CodeInternalError,
				wantErrCode: protocol.ErrInternal,
			},
			{
				name:        "IdenticalSessionID",
				returnID:    "ses_parent_same",
				wantCode:    protocol.CodeInternalError,
				wantErrCode: protocol.ErrInternal,
			},
			{
				name:        "UpstreamMethodNotFound",
				forkErr:     acp.NewMethodNotFound("session/fork"),
				wantCode:    protocol.CodeCapabilityUnsupported,
				wantErrCode: protocol.ErrCapabilityUnsupported,
			},
		} {
			t.Run("Handshake_"+tc.name, func(t *testing.T) {
				agent := newMockACPAgent()
				agent.forkReturnID = tc.returnID
				agent.forkErr = tc.forkErr

				d := NewOpenCodeDriver("").(*Driver)
				d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
					return newPipeTransport(agent), nil
				}

				_, err := d.StartForkedSession(ctx, adapter.SessionConfig{
					SessionID:       "sess-bad-fork-" + tc.name,
					ForkSourceToken: "ses_parent_same",
					WorktreePath:    t.TempDir(),
				})
				var rpcErr *protocol.RPCError
				if !errors.As(err, &rpcErr) || rpcErr.Code != tc.wantCode || rpcErr.ErrorCode != tc.wantErrCode {
					t.Fatalf("expected %d/%s, got %v", tc.wantCode, tc.wantErrCode, err)
				}
			})
		}

		// Live ForkSession empty / identical / RPC error checks.
		agent := newMockACPAgent()
		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}
		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-live-bad-fork",
			WorktreePath: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		forker := handle.(adapter.SessionForker)
		parentToken := handle.(adapter.ResumeTokenProvider).ResumeToken()

		for _, tc := range []struct {
			name        string
			returnID    string
			forkErr     error
			wantCode    int
			wantErrCode protocol.ErrorCode
		}{
			{
				name:        "EmptySessionID",
				returnID:    "",
				wantCode:    protocol.CodeInternalError,
				wantErrCode: protocol.ErrInternal,
			},
			{
				name:        "IdenticalToParent",
				returnID:    parentToken,
				wantCode:    protocol.CodeInternalError,
				wantErrCode: protocol.ErrInternal,
			},
			{
				name:        "UpstreamInvalidParams",
				forkErr:     acp.NewInvalidParams(map[string]any{"field": "sessionId"}),
				wantCode:    protocol.CodeInvalidParams,
				wantErrCode: protocol.ErrInvalidParams,
			},
		} {
			t.Run("Live_"+tc.name, func(t *testing.T) {
				agent.mu.Lock()
				agent.forkReturnID = tc.returnID
				agent.forkErr = tc.forkErr
				agent.mu.Unlock()

				_, err := forker.ForkSession(ctx, t.TempDir())
				var rpcErr *protocol.RPCError
				if !errors.As(err, &rpcErr) || rpcErr.Code != tc.wantCode || rpcErr.ErrorCode != tc.wantErrCode {
					t.Fatalf("expected %d/%s, got %v", tc.wantCode, tc.wantErrCode, err)
				}
				if got := handle.(adapter.ResumeTokenProvider).ResumeToken(); got != parentToken {
					t.Fatalf("parent ResumeToken mutated on failed live ForkSession: got %q, want %q", got, parentToken)
				}
			})
		}
	})
}

func TestLiveSessionForkerLifecycleAndBusyGuard(t *testing.T) {
	ctx := context.Background()
	parentWorktree := t.TempDir()
	childWorktree := t.TempDir()

	agent := newMockACPAgent()
	turnGateReady := make(chan struct{})
	turnGateRelease := make(chan struct{})
	var turnCount atomic.Int32

	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		n := turnCount.Add(1)
		if n == 1 {
			close(turnGateReady)
			<-turnGateRelease
		}
		_ = a.peer().SessionUpdate(pCtx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText(fmt.Sprintf("parent turn %d ok", n)),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	sink := newRecordingSink()
	d := NewOpenCodeDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-live-parent",
		WorktreePath: parentWorktree,
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}

	forker, ok := handle.(adapter.SessionForker)
	if !ok {
		t.Fatal("SessionHandle must implement adapter.SessionForker")
	}
	rtp := handle.(adapter.ResumeTokenProvider)
	parentToken := rtp.ResumeToken()
	if parentToken != "ses_subproc_1" {
		t.Fatalf("expected parent ResumeToken 'ses_subproc_1', got %q", parentToken)
	}

	// 1. Busy guard: ForkSession while a turn is active MUST fail with ErrSessionBusy!
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-busy-parent", Prompt: "work"}); err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}
	<-turnGateReady

	_, busyErr := forker.ForkSession(ctx, childWorktree)
	var rpcBusy *protocol.RPCError
	if !errors.As(busyErr, &rpcBusy) ||
		rpcBusy.Code != protocol.CodeConflict ||
		rpcBusy.ErrorCode != protocol.ErrSessionBusy {
		t.Fatalf("expected CodeConflict/ErrSessionBusy during active turn, got %v", busyErr)
	}
	agent.mu.Lock()
	busyForkCalls := agent.forkCalls
	agent.mu.Unlock()
	if busyForkCalls != 0 {
		t.Fatalf("expected zero session/fork RPCs during active turn, got %d", busyForkCalls)
	}

	close(turnGateRelease)
	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-busy-parent" {
				return true
			}
		}
		return false
	})

	// 2. Idle ForkSession with explicit targetCwd returns new token without mutating parent ResumeToken().
	agent.mu.Lock()
	agent.forkReturnID = "ses_live_fork_child_1"
	agent.mu.Unlock()

	forkedID, err := forker.ForkSession(ctx, childWorktree)
	if err != nil {
		t.Fatalf("live ForkSession(childWorktree) failed: %v", err)
	}
	if forkedID != "ses_live_fork_child_1" {
		t.Fatalf("expected forkedID 'ses_live_fork_child_1', got %q", forkedID)
	}
	agent.mu.Lock()
	lastReq := agent.lastForkReq
	agent.mu.Unlock()
	if lastReq.SessionId != acp.SessionId(parentToken) {
		t.Fatalf("expected ForkSession request SessionId %q, got %q", parentToken, lastReq.SessionId)
	}
	if lastReq.Cwd != childWorktree {
		t.Fatalf("expected ForkSession request Cwd %q, got %q", childWorktree, lastReq.Cwd)
	}
	if got := rtp.ResumeToken(); got != parentToken {
		t.Fatalf("parent ResumeToken MUST NOT mutate after live ForkSession: got %q, want %q", got, parentToken)
	}

	// 3. Idle ForkSession with empty targetCwd defaults to parent cwd.
	agent.mu.Lock()
	agent.forkReturnID = "ses_live_fork_child_2"
	agent.mu.Unlock()

	forkedID2, err := forker.ForkSession(ctx, "")
	if err != nil {
		t.Fatalf("live ForkSession('') failed: %v", err)
	}
	if forkedID2 != "ses_live_fork_child_2" {
		t.Fatalf("expected forkedID2 'ses_live_fork_child_2', got %q", forkedID2)
	}
	agent.mu.Lock()
	lastReq2 := agent.lastForkReq
	agent.mu.Unlock()
	if lastReq2.Cwd != parentWorktree {
		t.Fatalf("expected empty targetCwd to fall back to parent cwd %q, got %q", parentWorktree, lastReq2.Cwd)
	}
	if got := rtp.ResumeToken(); got != parentToken {
		t.Fatalf("parent ResumeToken MUST NOT mutate: got %q, want %q", got, parentToken)
	}

	// 4. Subsequent turn on parent still targets original parentToken.
	sink.reset()
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-parent-2", Prompt: "still parent"}); err != nil {
		t.Fatalf("parent turn 2 failed: %v", err)
	}
	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-parent-2" {
				return true
			}
		}
		return false
	})
	agent.mu.Lock()
	parentPromptSID := agent.lastPromptReq.SessionId
	agent.mu.Unlock()
	if string(parentPromptSID) != parentToken {
		t.Fatalf("expected parent turn 2 to use SessionId %q, got %q", parentToken, parentPromptSID)
	}

	// 5. Canceled context fails fast before RPC.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := forker.ForkSession(canceledCtx, childWorktree); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// 6. Missing active upstream acpSessionID fails with CodeInvalidRequest/ErrInvalidRequest.
	unbound := &sessionHandle{
		profile: openCodeProfile,
		cfg:     adapter.SessionConfig{SessionID: "sess-unbound"},
		agentCaps: acp.AgentCapabilities{
			SessionCapabilities: acp.SessionCapabilities{
				Fork: &acp.SessionForkCapabilities{},
			},
		},
	}
	_, unboundErr := unbound.ForkSession(ctx, childWorktree)
	var rpcUnbound *protocol.RPCError
	if !errors.As(unboundErr, &rpcUnbound) ||
		rpcUnbound.Code != protocol.CodeInvalidRequest ||
		rpcUnbound.ErrorCode != protocol.ErrInvalidRequest {
		t.Fatalf("expected CodeInvalidRequest/ErrInvalidRequest for unbound session, got %v", unboundErr)
	}

	// 7. Closed session fails with CodeConflict/ErrHarnessUnavailable.
	if err := handle.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	_, closedErr := forker.ForkSession(ctx, childWorktree)
	var rpcClosed *protocol.RPCError
	if !errors.As(closedErr, &rpcClosed) ||
		rpcClosed.Code != protocol.CodeConflict ||
		rpcClosed.ErrorCode != protocol.ErrHarnessUnavailable {
		t.Fatalf("expected CodeConflict/ErrHarnessUnavailable after Close, got %v", closedErr)
	}
}
