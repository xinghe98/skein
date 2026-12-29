package acp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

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
		switch mode {
		case "agy":
			_, _ = fmt.Fprintln(os.Stdout, "1.5.22")
		case "droid":
			_, _ = fmt.Fprintln(os.Stdout, "1.17.2")
		default:
			_, _ = fmt.Fprintln(os.Stdout, "1.19.6")
		}
		os.Exit(0)
	}

	// Verify environment hygiene from adapter.BuildHeadlessEnv.
	if os.Getenv("NO_COLOR") != "1" || os.Getenv("TERM") != "dumb" {
		_, _ = fmt.Fprintf(os.Stderr, "missing headless env hygiene: NO_COLOR=%q TERM=%q\n", os.Getenv("NO_COLOR"), os.Getenv("TERM"))
		os.Exit(2)
	}
	if wantCred := os.Getenv("SKEIN_TEST_EXPECT_CRED_FILE"); wantCred != "" {
		if got := os.Getenv("SKEIN_PEER_CRED_FILE"); got != wantCred {
			_, _ = fmt.Fprintf(os.Stderr, "peer cred env mismatch: got %q, want %q\n", got, wantCred)
			os.Exit(6)
		}
		if got := os.Getenv("SKEIN_SESSION_ID"); got != "sess-peer-test" {
			_, _ = fmt.Fprintf(os.Stderr, "session id env mismatch: got %q\n", got)
			os.Exit(7)
		}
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
	case "droid":
		wantCwd := os.Getenv(helperCwdKey)
		expected := []string{"exec", "--output-format", "acp", "--cwd", wantCwd}
		if !slices.Equal(args, expected) {
			_, _ = fmt.Fprintf(os.Stderr, "droid helper got unexpected args %v, want %v\n", args, expected)
			os.Exit(8)
		}
	}

	_, _ = fmt.Fprintln(os.Stderr, "helper diagnostic log on stderr")

	agent := newMockACPAgent()
	if os.Getenv("SKEIN_TEST_EMIT_COMMANDS") == "1" {
		agent.emitCommandsOnNew = []acp.AvailableCommand{
			{
				Name:        "/search",
				Description: "Search   the\ncodebase   for symbols",
				Input: &acp.AvailableCommandInput{
					Unstructured: &acp.UnstructuredCommandInput{Hint: "<query>"},
				},
			},
			{
				Name:        "review-pr",
				Description: "[skill] Review pull request diff",
			},
		}
	}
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
	agentCapsMeta     acp.Meta

	initCalls     int
	lastInitReq   acp.InitializeRequest
	newCalls      int
	resumeCalls   int
	loadCalls     int
	cancelCalls   int
	lastPromptReq acp.PromptRequest

	currentModel      string
	currentThought    string
	currentMode       string
	configCalls       []acp.SetSessionConfigOptionValueId
	emitCommandsOnNew []acp.AvailableCommand
	emitCommandsLoad  []acp.AvailableCommand

	promptHandler func(ctx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error)
	loadHandler   func(ctx context.Context, a *mockACPAgent, params acp.LoadSessionRequest) (acp.LoadSessionResponse, error)
}

var (
	_ acp.Agent       = (*mockACPAgent)(nil)
	_ acp.AgentLoader = (*mockACPAgent)(nil)
)

func newMockACPAgent() *mockACPAgent {
	return &mockACPAgent{
		enableResume:      true,
		enableLoadSession: true,
		currentModel:      "anthropic/claude-sonnet-4-5",
		currentThought:    "medium",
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

	return acp.InitializeResponse{
		ProtocolVersion: acp.ProtocolVersionNumber,
		AgentInfo: &acp.Implementation{
			Name:    "MockACPAgent",
			Version: "1.19.6",
		},
		AgentCapabilities: acp.AgentCapabilities{
			Meta:        a.agentCapsMeta,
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

func (a *mockACPAgent) NewSession(ctx context.Context, _ acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.mu.Lock()
	a.newCalls++
	opts := a.buildConfigOptionsLocked()
	cmds := slices.Clone(a.emitCommandsOnNew)
	conn := a.conn
	a.mu.Unlock()

	if len(cmds) > 0 && conn != nil {
		go func() {
			time.Sleep(10 * time.Millisecond)
			_ = conn.SessionUpdate(context.Background(), acp.SessionNotification{
				SessionId: "ses_subproc_1",
				Update: acp.SessionUpdate{
					AvailableCommandsUpdate: &acp.SessionAvailableCommandsUpdate{
						SessionUpdate:     "available_commands_update",
						AvailableCommands: cmds,
					},
				},
			})
		}()
	}

	return acp.NewSessionResponse{
		SessionId:     "ses_subproc_1",
		ConfigOptions: opts,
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
	loadCmds := slices.Clone(a.emitCommandsLoad)
	custom := a.loadHandler
	a.mu.Unlock()
	if custom != nil {
		return custom(ctx, a, params)
	}

	// Replay historical messages + session title update during LoadSession!
	_ = conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: params.SessionId,
		Update:    acp.UpdateUserMessageText("historical user prompt"),
	})
	_ = conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: params.SessionId,
		Update:    acp.UpdateAgentMessageText("historical assistant reply"),
	})
	if len(loadCmds) > 0 {
		_ = conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update: acp.SessionUpdate{
				AvailableCommandsUpdate: &acp.SessionAvailableCommandsUpdate{
					SessionUpdate:     "available_commands_update",
					AvailableCommands: loadCmds,
				},
			},
		})
	}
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

func (a *mockACPAgent) SetSessionConfigOption(_ context.Context, params acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if params.ValueId != nil {
		a.configCalls = append(a.configCalls, *params.ValueId)
		switch params.ValueId.ConfigId {
		case "model":
			a.currentModel = string(params.ValueId.Value)
		case "thought_level":
			a.currentThought = string(params.ValueId.Value)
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
		{
			name:        "DroidSubprocess",
			mode:        "droid",
			driver:      NewDroidDriver(os.Args[0]).(*Driver),
			wantVersion: "1.17.2",
			wantKind:    protocol.HarnessDroid,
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
			if len(info.Models) != 0 {
				t.Fatalf("expected Probe() to return nil/empty Models for %s (no hardcoded lists), got %+v", tc.wantKind, info.Models)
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
	if caps.CanSteer || !caps.CanResume || !caps.SupportsModelSwitch || !caps.SupportsApprovals || !caps.SupportsCancel {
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



// --- 6. Dynamic Model Discovery (`ModelDiscoverer`), ReasoningEffortSetter & ModelCatalogObserver ---

type rawRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rawACPPipeTransport struct {
	clientStdinW  *io.PipeWriter
	clientStdoutR *io.PipeReader
	agentStdoutW  *io.PipeWriter
	writeMu       sync.Mutex
	done          chan struct{}
	closeOnce     sync.Once
}

func newRawACPPipeTransport(handler func(req rawRPCRequest, send func(any))) *rawACPPipeTransport {
	agentStdinR, clientStdinW := io.Pipe()
	clientStdoutR, agentStdoutW := io.Pipe()
	rt := &rawACPPipeTransport{
		clientStdinW:  clientStdinW,
		clientStdoutR: clientStdoutR,
		agentStdoutW:  agentStdoutW,
		done:          make(chan struct{}),
	}

	send := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		rt.writeMu.Lock()
		_, _ = agentStdoutW.Write(append(b, '\n'))
		rt.writeMu.Unlock()
	}

	go func() {
		defer func() {
			_ = agentStdoutW.Close()
			close(rt.done)
		}()
		scanner := bufio.NewScanner(agentStdinR)
		scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var req rawRPCRequest
			if err := json.Unmarshal([]byte(line), &req); err != nil {
				continue
			}
			handler(req, send)
		}
	}()

	return rt
}

func (r *rawACPPipeTransport) sendNotification(method string, params any) {
	b, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return
	}
	r.writeMu.Lock()
	_, _ = r.agentStdoutW.Write(append(b, '\n'))
	r.writeMu.Unlock()
}

func (r *rawACPPipeTransport) Stdin() io.WriteCloser         { return r.clientStdinW }
func (r *rawACPPipeTransport) Stdout() io.ReadCloser         { return r.clientStdoutR }
func (r *rawACPPipeTransport) StderrTail(maxBytes int) string { return "raw mock pipe stderr" }
func (r *rawACPPipeTransport) Done() <-chan struct{}         { return r.done }
func (r *rawACPPipeTransport) Close(context.Context) error {
	r.closeOnce.Do(func() {
		_ = r.clientStdinW.Close()
		select {
		case <-r.done:
		case <-time.After(500 * time.Millisecond):
			_ = r.agentStdoutW.Close()
			_ = r.clientStdoutR.Close()
		}
	})
	return nil
}

func TestOpenCodeModelDiscovererFlat500GroupedSessionOptionsAndClose(t *testing.T) {
	ctx := context.Background()

	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-1")
	ocCfgDir := filepath.Join(fakeHome, ".config", "opencode")
	if err := os.MkdirAll(ocCfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ocCfgPath := filepath.Join(ocCfgDir, "opencode.json")
	if err := os.WriteFile(ocCfgPath, []byte(`{"model":"anthropic/claude-sonnet-4-5"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	drv := NewOpenCodeDriver("").(*Driver)
	if drv.DiscoveryTimeout() != 25*time.Second {
		t.Fatalf("OpenCode DiscoveryTimeout() = %v, want 25s", drv.DiscoveryTimeout())
	}

	fp1, err := drv.ContextFingerprint(ctx)
	if err != nil || fp1 == "" {
		t.Fatalf("ContextFingerprint failed: fp=%q err=%v", fp1, err)
	}

	t.Run("flat_500_plus_and_session_options_zero_ghost", func(t *testing.T) {
		var mu sync.Mutex
		var methods []string

		flatOpts := make([]map[string]any, 0, 510)
		flatOpts = append(flatOpts,
			map[string]any{"value": "openrouter/anthropic/claude-haiku-5.5", "name": "OpenRouter/Claude Haiku 5.5"},
			map[string]any{"value": "anthropic/claude-sonnet-4-5", "name": "Anthropic/Claude Sonnet 4.5"},
		)
		for i := 0; i < 508; i++ {
			flatOpts = append(flatOpts, map[string]any{
				"value": fmt.Sprintf("openrouter/vendor/model-%03d", i),
				"name":  fmt.Sprintf("OpenRouter/Model %03d", i),
			})
		}

		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				mu.Lock()
				methods = append(methods, req.Method)
				mu.Unlock()
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"protocolVersion": 1,
							"agentCapabilities": map[string]any{
								"sessionCapabilities": map[string]any{
									"options": map[string]any{},
								},
							},
						},
					})
				case "session/options":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"configOptions": []map[string]any{
								{
									"id":           "model",
									"name":         "Model",
									"type":         "select",
									"category":     "model",
									"currentValue": "anthropic/claude-sonnet-4-5",
									"options":      flatOpts,
								},
							},
						},
					})
				}
			}), nil
		}

		res, err := d.DiscoverModels(ctx)
		if err != nil {
			t.Fatalf("DiscoverModels failed: %v", err)
		}
		if len(res.Models) != 510 {
			t.Fatalf("expected 510 discovered OpenCode models, got %d", len(res.Models))
		}
		// Default hoisted to index 0!
		if res.Models[0].ID != "anthropic/claude-sonnet-4-5" || !res.Models[0].Default || res.Models[0].Provider != "Anthropic" || res.Models[0].DisplayName != "Claude Sonnet 4.5" {
			t.Fatalf("unexpected hoisted default model[0]: %+v", res.Models[0])
		}
		// OpenRouter/Claude Haiku 5.5 split cleanly!
		if res.Models[1].ID != "openrouter/anthropic/claude-haiku-5.5" || res.Models[1].Provider != "OpenRouter" || res.Models[1].DisplayName != "Claude Haiku 5.5" {
			t.Fatalf("expected OpenRouter provider & clean display name on model[1], got %+v", res.Models[1])
		}
		mu.Lock()
		gotMethods := slices.Clone(methods)
		mu.Unlock()
		if !slices.Equal(gotMethods, []string{"initialize", "session/options"}) {
			t.Fatalf("expected zero-ghost sequence [initialize session/options], got %v", gotMethods)
		}
	})

	t.Run("grouped_options_and_session_new_plus_close", func(t *testing.T) {
		var mu sync.Mutex
		var methods []string
		var closedSID string

		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				mu.Lock()
				methods = append(methods, req.Method)
				mu.Unlock()
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"protocolVersion": 1,
							"agentCapabilities": map[string]any{
								"sessionCapabilities": map[string]any{
									"close": map[string]any{},
								},
							},
						},
					})
				case "session/new":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"sessionId": "ses_temp_discover_99",
							"configOptions": []map[string]any{
								{
									"id":           "model",
									"name":         "Model",
									"type":         "select",
									"category":     "model",
									"currentValue": "opencode/big-pickle",
									"options": []map[string]any{
										{
											"group": "openrouter",
											"name":  "OpenRouter",
											"options": []map[string]any{
												{"value": "openrouter/deepseek/r1", "name": "OpenRouter/DeepSeek R1"},
											},
										},
										{
											"group": "opencode",
											"name":  "OpenCode",
											"options": []map[string]any{
												{"value": "opencode/big-pickle", "name": "Big Pickle"},
											},
										},
									},
								},
							},
						},
					})
				case "session/close":
					var cp struct {
						SessionID string `json:"sessionId"`
					}
					_ = json.Unmarshal(req.Params, &cp)
					mu.Lock()
					closedSID = cp.SessionID
					mu.Unlock()
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  map[string]any{},
					})
				}
			}), nil
		}

		res, err := d.DiscoverModels(ctx)
		if err != nil {
			t.Fatalf("DiscoverModels (grouped) failed: %v", err)
		}
		if len(res.Models) != 2 {
			t.Fatalf("expected 2 grouped models, got %d: %+v", len(res.Models), res.Models)
		}
		if res.Models[0].ID != "opencode/big-pickle" || !res.Models[0].Default || res.Models[0].Provider != "OpenCode" {
			t.Fatalf("unexpected hoisted default model[0]: %+v", res.Models[0])
		}
		if res.Models[1].ID != "openrouter/deepseek/r1" || res.Models[1].Provider != "OpenRouter" || res.Models[1].DisplayName != "DeepSeek R1" {
			t.Fatalf("unexpected grouped model[1]: %+v", res.Models[1])
		}
		mu.Lock()
		gotMethods := slices.Clone(methods)
		gotClosed := closedSID
		mu.Unlock()
		if !slices.Equal(gotMethods, []string{"initialize", "session/new", "session/close"}) {
			t.Fatalf("expected [initialize session/new session/close], got %v", gotMethods)
		}
		if gotClosed != "ses_temp_discover_99" {
			t.Fatalf("expected session/close for ses_temp_discover_99, got %q", gotClosed)
		}
	})

	// Mutate opencode.json -> ContextFingerprint must invalidate.
	if err := os.WriteFile(ocCfgPath, []byte(`{"model":"openai/gpt-5.3-codex"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fp2, err := drv.ContextFingerprint(ctx)
	if err != nil || fp2 == fp1 {
		t.Fatalf("expected OpenCode ContextFingerprint to change on opencode.json edit: fp1=%q fp2=%q err=%v", fp1, fp2, err)
	}
}

func antigravity15xPayload(currentModel, currentThought string) map[string]any {
	thoughtOpts := []map[string]any{
		{"value": "low", "name": "Low"},
		{"value": "medium", "name": "Medium"},
		{"value": "high", "name": "High"},
	}
	if currentModel == "gemini-4-neon" || currentModel == "gpt-5.3-codex" || currentModel == "default" {
		thoughtOpts = append(thoughtOpts, map[string]any{"value": "xhigh", "name": "XHigh"})
	}
	return map[string]any{
		"sessionId": "ses_agy_15x",
		"configOptions": []map[string]any{
			{
				"id":           "model",
				"name":         "Model",
				"type":         "select",
				"category":     "model",
				"currentValue": currentModel,
				"options": []map[string]any{
					{"value": "default", "name": "Default"},
					{"value": "gemini-4-carbon", "name": "Gemini 4 Carbon"},
					{"value": "gemini-4-neon", "name": "Gemini 4 Neon"},
					{"value": "claude-opus-5-5", "name": "Claude Opus 5.5"},
					{"value": "claude-sonnet-4-6", "name": "Claude Sonnet 4.6"},
					{"value": "claude-haiku-4-5", "name": "Claude Haiku 4.5"},
					{"value": "gpt-5.3-codex", "name": "GPT-5.3 Codex"},
					{"value": "gemini-pro-orchestrator-v1", "name": "Gemini Pro Orchestrator"},
					{"value": "gemini-2.5-pro", "name": "Gemini 2.5 Pro (Preview)"},
				},
			},
			{
				"id":           "thought_level",
				"name":         "Thought Level",
				"type":         "select",
				"category":     "thought_level",
				"currentValue": currentThought,
				"options":      thoughtOpts,
			},
		},
		"models": map[string]any{
			"currentModelId": "gemini-4-neon-high",
			"availableModels": []map[string]any{
				{"modelId": "gemini-4-neon-low", "name": "Gemini 4 Neon (Low)"},
				{"modelId": "gemini-4-neon-medium", "name": "Gemini 4 Neon (Medium)"},
				{"modelId": "gemini-4-neon-high", "name": "Gemini 4 Neon (High)"},
				{"modelId": "gemini-4-neon-xhigh", "name": "Gemini 4 Neon (XHigh)"},
				{"modelId": "gemini-4-carbon-low", "name": "Gemini 4 Carbon (Low)"},
				{"modelId": "gemini-4-carbon-medium", "name": "Gemini 4 Carbon (Medium)"},
				{"modelId": "gemini-4-carbon-high", "name": "Gemini 4 Carbon (High)"},
				{"modelId": "claude-opus-5-5-low", "name": "Claude Opus 5.5 (Low)"},
				{"modelId": "claude-opus-5-5-medium", "name": "Claude Opus 5.5 (Medium)"},
				{"modelId": "claude-opus-5-5-high", "name": "Claude Opus 5.5 (High)"},
				{"modelId": "claude-sonnet-4-6-low", "name": "Claude Sonnet 4.6 (Low)"},
				{"modelId": "claude-sonnet-4-6-medium", "name": "Claude Sonnet 4.6 (Medium)"},
				{"modelId": "claude-sonnet-4-6-high", "name": "Claude Sonnet 4.6 (High)"},
				{"modelId": "claude-haiku-4-5-low", "name": "Claude Haiku 4.5 (Low)"},
				{"modelId": "claude-haiku-4-5-medium", "name": "Claude Haiku 4.5 (Medium)"},
				{"modelId": "gpt-5.3-codex-low", "name": "GPT-5.3 Codex (Low)"},
				{"modelId": "gpt-5.3-codex-medium", "name": "GPT-5.3 Codex (Medium)"},
				{"modelId": "gpt-5.3-codex-high", "name": "GPT-5.3 Codex (High)"},
				{"modelId": "gpt-5.3-codex-xhigh", "name": "GPT-5.3 Codex (XHigh)"},
				{"modelId": "gemini-pro-orchestrator-v1", "name": "Gemini Pro Orchestrator"},
			},
		},
	}
}

func TestAntigravityModelDiscovererReal15xLegacyModelsComplianceAndAuth(t *testing.T) {
	ctx := context.Background()

	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("GEMINI_API_KEY", "gm-secret-1")
	geminiDir := filepath.Join(fakeHome, ".gemini")
	if err := os.MkdirAll(geminiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(geminiDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"auth":"oauth"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	drv := NewAntigravityDriver("").(*Driver)
	if drv.DiscoveryTimeout() != 90*time.Second {
		t.Fatalf("Antigravity DiscoveryTimeout() = %v, want 90s", drv.DiscoveryTimeout())
	}

	fp1, err := drv.ContextFingerprint(ctx)
	if err != nil || fp1 == "" {
		t.Fatalf("ContextFingerprint failed: fp=%q err=%v", fp1, err)
	}

	t.Run("antigravity_15x_exact_per_model_efforts", func(t *testing.T) {
		var spawnedArgs []string
		d := NewAntigravityDriver("").(*Driver)
		d.testSpawnAttempted = func(_ string, args []string) {
			spawnedArgs = slices.Clone(args)
		}
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"protocolVersion": 1,
							"agentCapabilities": map[string]any{
								"sessionCapabilities": map[string]any{},
							},
						},
					})
				case "session/new":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  antigravity15xPayload("default", "high"),
					})
				}
			}), nil
		}

		res, err := d.DiscoverModels(ctx)
		if err != nil {
			t.Fatalf("Antigravity DiscoverModels failed: %v", err)
		}
		if !slices.Equal(spawnedArgs, adapter.AntigravityACPArgs()) {
			t.Fatalf("expected canonical Antigravity ACP args %v, got %v", adapter.AntigravityACPArgs(), spawnedArgs)
		}
		if len(res.Models) != 8 {
			t.Fatalf("expected 8 base models (synthetic 'default' dropped), got %d: %+v", len(res.Models), res.Models)
		}

		// Default resolved from legacyModels.currentModelId ("gemini-4-neon-high") and hoisted to index 0!
		if res.Models[0].ID != "gemini-4-neon" || !res.Models[0].Default || res.Models[0].Provider != "Google" {
			t.Fatalf("expected gemini-4-neon hoisted to index 0 as default, got %+v", res.Models[0])
		}

		byID := make(map[string]protocol.ModelInfo, len(res.Models))
		for _, m := range res.Models {
			byID[m.ID] = m
		}

		if m := byID["gemini-4-neon"]; !slices.Equal(m.Efforts, []string{"low", "medium", "high", "xhigh"}) || m.ReasoningEffort != "high" {
			t.Fatalf("gemini-4-neon expected [low medium high xhigh] + effort=high, got %+v", m)
		}
		if m := byID["gemini-4-carbon"]; !slices.Equal(m.Efforts, []string{"low", "medium", "high"}) || m.Provider != "Google" {
			t.Fatalf("gemini-4-carbon expected [low medium high], got %+v", m)
		}
		if m := byID["claude-opus-5-5"]; !slices.Equal(m.Efforts, []string{"low", "medium", "high"}) || m.Provider != "Anthropic" {
			t.Fatalf("claude-opus-5-5 expected [low medium high] + Anthropic, got %+v", m)
		}
		if m := byID["claude-haiku-4-5"]; !slices.Equal(m.Efforts, []string{"low", "medium"}) || m.ReasoningEffort != "" {
			t.Fatalf("claude-haiku-4-5 expected [low medium] + empty effort (high not valid), got %+v", m)
		}
		if m := byID["gpt-5.3-codex"]; !slices.Equal(m.Efforts, []string{"low", "medium", "high", "xhigh"}) || m.Provider != "OpenAI" {
			t.Fatalf("gpt-5.3-codex expected [low medium high xhigh] + OpenAI, got %+v", m)
		}
		if m := byID["gemini-pro-orchestrator-v1"]; len(m.Efforts) != 0 || m.ReasoningEffort != "" || m.Provider != "Google" {
			t.Fatalf("gemini-pro-orchestrator-v1 must have NO efforts, got %+v", m)
		}
		if m := byID["gemini-2.5-pro"]; m.DisplayName != "Gemini 2.5 Pro (Preview)" {
			t.Fatalf("expected non-effort parenthetical '(Preview)' preserved, got %q", m.DisplayName)
		}
	})

	t.Run("antigravity_12_collapsed_config_options", func(t *testing.T) {
		d := NewAntigravityDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  map[string]any{"protocolVersion": 1},
					})
				case "session/new":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"sessionId": "ses_agy_12",
							"configOptions": []map[string]any{
								{
									"id":           "model",
									"name":         "Model",
									"type":         "select",
									"category":     "model",
									"currentValue": "gemini-4-neon-xhigh",
									"options": []map[string]any{
										{"value": "gemini-4-neon-low", "name": "Gemini 4 Neon (Low)"},
										{"value": "gemini-4-neon-high", "name": "Gemini 4 Neon (High)"},
										{"value": "gemini-4-neon-xhigh", "name": "Gemini 4 Neon (Extra High)"},
										{"value": "gemini-pro-orchestrator-v1", "name": "Gemini Pro Orchestrator"},
									},
								},
							},
						},
					})
				}
			}), nil
		}

		res, err := d.DiscoverModels(ctx)
		if err != nil {
			t.Fatalf("Antigravity 1.2 DiscoverModels failed: %v", err)
		}
		if len(res.Models) != 2 {
			t.Fatalf("expected 2 collapsed base models, got %d: %+v", len(res.Models), res.Models)
		}
		if res.Models[0].ID != "gemini-4-neon" || !res.Models[0].Default || res.Models[0].ReasoningEffort != "xhigh" || !slices.Equal(res.Models[0].Efforts, []string{"low", "high", "xhigh"}) {
			t.Fatalf("unexpected collapsed model[0]: %+v", res.Models[0])
		}
		if res.Models[1].ID != "gemini-pro-orchestrator-v1" || len(res.Models[1].Efforts) != 0 {
			t.Fatalf("unexpected uncollapsed model[1]: %+v", res.Models[1])
		}
	})

	t.Run("legacy_only_fallback_without_config_options", func(t *testing.T) {
		d := NewAntigravityDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  map[string]any{"protocolVersion": 1},
					})
				case "session/new":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"sessionId": "ses_legacy",
							"models": map[string]any{
								"currentModelId": "claude-opus-5-5-high",
								"availableModels": []map[string]any{
									{"modelId": "gemini-4-neon-low", "name": "Gemini 4 Neon (Low)"},
									{"modelId": "claude-opus-5-5-medium", "name": "Claude Opus 5.5 (Medium)"},
									{"modelId": "claude-opus-5-5-high", "name": "Claude Opus 5.5 (High)"},
								},
							},
						},
					})
				}
			}), nil
		}

		res, err := d.DiscoverModels(ctx)
		if err != nil {
			t.Fatalf("legacy-only DiscoverModels failed: %v", err)
		}
		if len(res.Models) != 2 {
			t.Fatalf("expected 2 models from legacy fallback, got %d: %+v", len(res.Models), res.Models)
		}
		if res.Models[0].ID != "claude-opus-5-5" || !res.Models[0].Default || res.Models[0].ReasoningEffort != "high" || !slices.Equal(res.Models[0].Efforts, []string{"medium", "high"}) {
			t.Fatalf("unexpected hoisted legacy model[0]: %+v", res.Models[0])
		}
	})

	t.Run("auth_required_minus_32000_fast_fail", func(t *testing.T) {
		d := NewAntigravityDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  map[string]any{"protocolVersion": 1},
					})
				case "session/new":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"error": map[string]any{
							"code":    -32000,
							"message": "authRequired: please run agy login",
						},
					})
				}
			}), nil
		}

		_, err := d.DiscoverModels(ctx)
		var catErr *adapter.CatalogError
		if !errors.As(err, &catErr) || catErr.Code != adapter.CatalogFailAuthRequired {
			t.Fatalf("expected CatalogFailAuthRequired for -32000, got %v", err)
		}
		if catErr.AllowsStale() {
			t.Fatal("CatalogFailAuthRequired must invalidate stale cache")
		}
	})

	t.Run("missing_executable", func(t *testing.T) {
		missingDrv := NewAntigravityDriver(filepath.Join(t.TempDir(), "missing-agy.exe")).(*Driver)
		_, err := missingDrv.DiscoverModels(ctx)
		var catErr *adapter.CatalogError
		if !errors.As(err, &catErr) || catErr.Code != adapter.CatalogFailMissingExecutable {
			t.Fatalf("expected CatalogFailMissingExecutable, got %v", err)
		}
		if catErr.AllowsStale() {
			t.Fatal("CatalogFailMissingExecutable must invalidate stale cache")
		}
	})

	t.Run("antigravity_compliance_blocks_print_in_discover_before_spawn", func(t *testing.T) {
		for _, badArgs := range [][]string{
			{"-p", "list models"},
			{"--print", "list models"},
			{"acp", "--stdio", "--disable-telemetry", "-p"},
			{"acp", "--stdio", "--disable-telemetry", "--print=json"},
		} {
			spawned := false
			d := NewAntigravityDriver(os.Args[0]).(*Driver)
			d.testArgsOverride = badArgs
			d.testSpawnAttempted = func(string, []string) { spawned = true }
			d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
				spawned = true
				return nil, errors.New("unreachable")
			}

			_, err := d.DiscoverModels(ctx)
			if err == nil {
				t.Fatalf("expected compliance error for %v, got nil", badArgs)
			}
			if spawned {
				t.Fatalf("SECURITY VIOLATION: DiscoverModels attempted spawn for forbidden args %v", badArgs)
			}
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodePolicyViolation || rpcErr.ErrorCode != protocol.ErrAntigravityPrintBlocked {
				t.Fatalf("expected CodePolicyViolation/ErrAntigravityPrintBlocked for %v, got %v", badArgs, err)
			}
		}
	})

	// Mutate ~/.gemini/settings.json -> ContextFingerprint must invalidate.
	if err := os.WriteFile(settingsPath, []byte(`{"auth":"api_key"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fp2, err := drv.ContextFingerprint(ctx)
	if err != nil || fp2 == fp1 {
		t.Fatalf("expected Antigravity ContextFingerprint to change on settings.json edit: fp1=%q fp2=%q err=%v", fp1, fp2, err)
	}
}

func TestLiveACPSetReasoningEffortTwoPassStartupAndModelCatalogObserver(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var (
		mu             sync.Mutex
		currModel      = "claude-opus-5-5"
		currThought    = "high"
		setOptionCalls []struct{ ConfigID, Value string }
		rawTransport   *rawACPPipeTransport
	)

	sink := newRecordingSink()
	d := NewAntigravityDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		rawTransport = newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
			switch req.Method {
			case "initialize":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"protocolVersion": 1,
						"agentCapabilities": map[string]any{
							"sessionCapabilities": map[string]any{
								"close": map[string]any{},
							},
						},
					},
				})
			case "session/new":
				mu.Lock()
				payload := antigravity15xPayload(currModel, currThought)
				mu.Unlock()
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  payload,
				})
			case "session/set_config_option":
				var p struct {
					SessionID string `json:"sessionId"`
					ConfigID  string `json:"configId"`
					Value     string `json:"value"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mu.Lock()
				setOptionCalls = append(setOptionCalls, struct{ ConfigID, Value string }{p.ConfigID, p.Value})
				switch p.ConfigID {
				case "model":
					currModel = p.Value
				case "thought_level":
					currThought = p.Value
				}
				payload := antigravity15xPayload(currModel, currThought)
				mu.Unlock()
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"configOptions": payload["configOptions"],
					},
				})
			case "session/close":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{},
				})
			}
		})
		return rawTransport, nil
	}

	// Start with Model="gemini-4-neon" + ReasoningEffort="xhigh":
	// Must run two-pass: model first (enabling xhigh in thought_level), thought_level second!
	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:       "sess-agy-effort",
		WorktreePath:    t.TempDir(),
		Model:           "gemini-4-neon",
		ReasoningEffort: "xhigh",
		Sink:            sink,
	})
	if err != nil {
		t.Fatalf("StartSession with two-pass model+effort failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	mu.Lock()
	initialCalls := slices.Clone(setOptionCalls)
	mu.Unlock()
	if len(initialCalls) != 2 ||
		initialCalls[0].ConfigID != "model" || initialCalls[0].Value != "gemini-4-neon" ||
		initialCalls[1].ConfigID != "thought_level" || initialCalls[1].Value != "xhigh" {
		t.Fatalf("expected two-pass [model=gemini-4-neon, thought_level=xhigh], got %+v", initialCalls)
	}

	// Verify stdout tee captured raw legacy `models.availableModels` so per-model efforts are exact!
	obs, ok := handle.(adapter.ModelCatalogObserver)
	if !ok {
		t.Fatal("ACP sessionHandle does not implement adapter.ModelCatalogObserver")
	}
	discovered := obs.DiscoveredModels()
	if len(discovered) != 8 {
		t.Fatalf("expected 8 discovered models via stdout tee + configOptions, got %d: %+v", len(discovered), discovered)
	}
	byID := make(map[string]protocol.ModelInfo, len(discovered))
	for _, m := range discovered {
		byID[m.ID] = m
	}
	if !slices.Equal(byID["gemini-4-neon"].Efforts, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("expected gemini-4-neon exact efforts via stdout tee, got %v", byID["gemini-4-neon"].Efforts)
	}
	if !slices.Equal(byID["claude-opus-5-5"].Efforts, []string{"low", "medium", "high"}) {
		t.Fatalf("expected claude-opus-5-5 exact efforts via stdout tee, got %v", byID["claude-opus-5-5"].Efforts)
	}
	if len(byID["gemini-pro-orchestrator-v1"].Efforts) != 0 {
		t.Fatalf("expected gemini-pro-orchestrator-v1 to have no efforts, got %v", byID["gemini-pro-orchestrator-v1"].Efforts)
	}

	// Test dynamic SetReasoningEffort via ReasoningEffortSetter!
	setter, ok := handle.(adapter.ReasoningEffortSetter)
	if !ok {
		t.Fatal("ACP sessionHandle does not implement adapter.ReasoningEffortSetter")
	}
	if err := setter.SetReasoningEffort(ctx, "medium"); err != nil {
		t.Fatalf("SetReasoningEffort(medium) failed: %v", err)
	}
	mu.Lock()
	afterEffortCalls := slices.Clone(setOptionCalls)
	mu.Unlock()
	if len(afterEffortCalls) != 3 || afterEffortCalls[2].ConfigID != "thought_level" || afterEffortCalls[2].Value != "medium" {
		t.Fatalf("expected 3rd config call thought_level=medium, got %+v", afterEffortCalls)
	}

	evs := sink.waitFor(t, 3*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventSessionUpdated {
				if sess, ok := e.payload.(protocol.Session); ok && sess.ReasoningEffort == "medium" {
					return true
				}
			}
		}
		return false
	})
	if len(evs) == 0 {
		t.Fatal("expected EventSessionUpdated with ReasoningEffort=medium")
	}

	// Test ModelCatalogObserver SetOnModelsChanged fires on upstream ConfigOptionUpdate!
	modelsCh := make(chan []protocol.ModelInfo, 1)
	obs.SetOnModelsChanged(func(models []protocol.ModelInfo) {
		select {
		case modelsCh <- models:
		default:
		}
	})

	rawTransport.sendNotification("session/update", map[string]any{
		"sessionId": "ses_agy_15x",
		"update": map[string]any{
			"sessionUpdate": "config_option_update",
			"configOptions": []map[string]any{
				{
					"id":           "model",
					"name":         "Model",
					"type":         "select",
					"category":     "model",
					"currentValue": "gemini-4-ultra",
					"options": []map[string]any{
						{"value": "gemini-4-neon", "name": "Gemini 4 Neon"},
						{"value": "gemini-4-ultra", "name": "Gemini 4 Ultra"},
					},
				},
			},
		},
	})

	select {
	case updated := <-modelsCh:
		if len(updated) != 2 || updated[0].ID != "gemini-4-ultra" || !updated[0].Default {
			t.Fatalf("unexpected updated models from ConfigOptionUpdate callback: %+v", updated)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ModelCatalogObserver.SetOnModelsChanged callback on ConfigOptionUpdate")
	}
}

// --- 7. Live Slash Command Capture (`CommandCatalogObserver`) & Discovery (`CommandDiscoverer`) ---

func TestACPCommandCatalogObserverLiveAndDuringLoadSessionReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t.Run("captured_during_load_session_replay_and_live_updates", func(t *testing.T) {
		agent := newMockACPAgent()
		agent.enableResume = false
		agent.enableLoadSession = true
		longDesc := strings.Repeat("word ", 50)
		skillMeta, _ := acp.NewMeta(map[string]any{"source": "skill"})
		agent.emitCommandsLoad = []acp.AvailableCommand{
			{
				Name:        "/create_plan",
				Description: "Create a\n  detailed   plan",
				Input: &acp.AvailableCommandInput{
					Unstructured: &acp.UnstructuredCommandInput{Hint: "  <goal>  "},
				},
			},
			{
				Name:        "my-skill",
				Description: longDesc,
				Meta:        skillMeta,
			},
			{
				// Case-insensitive duplicate should fold into first occurrence.
				Name:        "CREATE_PLAN",
				Description: "duplicate description",
			},
		}

		sink := newRecordingSink()
		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-acp-cmd-replay",
			ResumeToken:  "ses_replay_cmds",
			WorktreePath: t.TempDir(),
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession(LoadSession) failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		obs, ok := handle.(adapter.CommandCatalogObserver)
		if !ok {
			t.Fatal("ACP sessionHandle does not implement adapter.CommandCatalogObserver")
		}

		// Historical message chunks must still be suppressed, while available_commands_update WAS captured!
		for _, ev := range sink.snapshot() {
			if ev.typ == protocol.EventMessageDelta || ev.typ == protocol.EventMessageCompleted {
				t.Fatalf("historical replay event leaked during LoadSession: %+v", ev)
			}
		}

		cmds := obs.DiscoveredCommands()
		if len(cmds) != 2 {
			t.Fatalf("expected 2 deduplicated commands captured during LoadSession replay, got %d: %+v", len(cmds), cmds)
		}
		if cmds[0].Name != "create_plan" || cmds[0].Description != "Create a detailed plan" || cmds[0].InputHint != "<goal>" || cmds[0].Source != "agent" {
			t.Fatalf("unexpected replay cmd[0]: %+v", cmds[0])
		}
		if cmds[1].Name != "my-skill" || cmds[1].Source != "skill" || len([]rune(cmds[1].Description)) > maxSlashCommandDescriptionRunes || !strings.HasSuffix(cmds[1].Description, "…") {
			t.Fatalf("unexpected replay cmd[1]: %+v (len=%d)", cmds[1], len([]rune(cmds[1].Description)))
		}

		// Defensive clone check: mutating returned slice must not mutate internal state.
		cmds[0].Name = "tampered"
		if got := obs.DiscoveredCommands(); got[0].Name != "create_plan" {
			t.Fatalf("DiscoveredCommands did not return defensive clone: got %q", got[0].Name)
		}

		// Register callback and send a live available_commands_update notification.
		cbCh := make(chan []protocol.SlashCommand, 1)
		obs.SetOnCommandsChanged(func(updated []protocol.SlashCommand) {
			select {
			case cbCh <- updated:
			default:
			}
		})

		if err := agent.peer().SessionUpdate(ctx, acp.SessionNotification{
			SessionId: "ses_replay_cmds",
			Update: acp.SessionUpdate{
				AvailableCommandsUpdate: &acp.SessionAvailableCommandsUpdate{
					SessionUpdate: "available_commands_update",
					AvailableCommands: []acp.AvailableCommand{
						{
							Name:        "/review",
							Description: "Review uncommitted changes",
							Input: &acp.AvailableCommandInput{
								Unstructured: &acp.UnstructuredCommandInput{Hint: "[branch]"},
							},
						},
					},
				},
			},
		}); err != nil {
			t.Fatalf("SessionUpdate(AvailableCommandsUpdate) failed: %v", err)
		}

		select {
		case updated := <-cbCh:
			if len(updated) != 1 || updated[0].Name != "review" || updated[0].InputHint != "[branch]" || updated[0].Source != "agent" {
				t.Fatalf("unexpected live updated commands: %+v", updated)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for SetOnCommandsChanged callback")
		}

		// Direct bridge check while suppressReplay == true fires SetOnCommandsChanged too.
		sh := handle.(*sessionHandle)
		sh.mu.Lock()
		sh.suppressReplay = true
		sh.mu.Unlock()
		if err := sh.bridge.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: "ses_replay_cmds",
			Update: acp.SessionUpdate{
				AvailableCommandsUpdate: &acp.SessionAvailableCommandsUpdate{
					SessionUpdate: "available_commands_update",
					AvailableCommands: []acp.AvailableCommand{
						{Name: "compact", Description: "Compact context"},
					},
				},
			},
		}); err != nil {
			t.Fatalf("bridge.SessionUpdate(suppressReplay=true) failed: %v", err)
		}
		sh.mu.Lock()
		sh.suppressReplay = false
		sh.mu.Unlock()

		select {
		case updated := <-cbCh:
			if len(updated) != 1 || updated[0].Name != "compact" {
				t.Fatalf("expected compact command during suppressReplay=true, got %+v", updated)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for SetOnCommandsChanged during suppressReplay=true")
		}
	})
}

func TestACPCommandDiscovererAndAntigravityCompliance(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t.Run("discovers_commands_with_hint_description_and_session_close", func(t *testing.T) {
		var (
			mu        sync.Mutex
			methods   []string
			closedSID string
			gotCwd    string
		)
		workDir := t.TempDir()

		d := NewOpenCodeDriver("").(*Driver)
		disc, ok := adapter.Driver(d).(adapter.CommandDiscoverer)
		if !ok {
			t.Fatal("ACP Driver does not implement adapter.CommandDiscoverer")
		}
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			var rt *rawACPPipeTransport
			rt = newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				mu.Lock()
				methods = append(methods, req.Method)
				mu.Unlock()
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"protocolVersion": 1,
							"agentCapabilities": map[string]any{
								"sessionCapabilities": map[string]any{
									"close": map[string]any{},
								},
							},
						},
					})
				case "session/new":
					var p struct {
						Cwd string `json:"cwd"`
					}
					_ = json.Unmarshal(req.Params, &p)
					mu.Lock()
					gotCwd = p.Cwd
					mu.Unlock()
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"sessionId": "ses_cmd_disc_1",
						},
					})
					// Emit available_commands_update right after session/new responds.
					go func() {
						time.Sleep(15 * time.Millisecond)
						rt.sendNotification("session/update", map[string]any{
							"sessionId": "ses_cmd_disc_1",
							"update": map[string]any{
								"sessionUpdate": "available_commands_update",
								"availableCommands": []map[string]any{
									{
										"name":        "/plan",
										"description": "Draft a\n  step-by-step   plan",
										"input":       map[string]any{"hint": "<task description>"},
									},
									{
										"name":        "deploy-check",
										"description": "Skill: Verify release checklist",
										"_meta":       map[string]any{"source": "skill"},
									},
									{
										"name":        "PLAN",
										"description": "Duplicate ignored",
									},
								},
							},
						})
					}()
				case "session/close":
					var cp struct {
						SessionID string `json:"sessionId"`
					}
					_ = json.Unmarshal(req.Params, &cp)
					mu.Lock()
					closedSID = cp.SessionID
					mu.Unlock()
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  map[string]any{},
					})
				}
			})
			return rt, nil
		}

		cmds, err := disc.DiscoverCommands(ctx, workDir)
		if err != nil {
			t.Fatalf("DiscoverCommands failed: %v", err)
		}
		if len(cmds) != 2 {
			t.Fatalf("expected 2 normalized commands, got %d: %+v", len(cmds), cmds)
		}
		if cmds[0].Name != "plan" || cmds[0].Description != "Draft a step-by-step plan" || cmds[0].InputHint != "<task description>" || cmds[0].Source != "agent" {
			t.Fatalf("unexpected cmd[0]: %+v", cmds[0])
		}
		if cmds[1].Name != "deploy-check" || cmds[1].Description != "Skill: Verify release checklist" || cmds[1].Source != "skill" {
			t.Fatalf("unexpected cmd[1]: %+v", cmds[1])
		}

		mu.Lock()
		gotMethods := slices.Clone(methods)
		gotClosed := closedSID
		seenCwd := gotCwd
		mu.Unlock()
		if !slices.Equal(gotMethods, []string{"initialize", "session/new", "session/close"}) {
			t.Fatalf("expected [initialize session/new session/close], got %v", gotMethods)
		}
		if gotClosed != "ses_cmd_disc_1" {
			t.Fatalf("expected session/close for ses_cmd_disc_1, got %q", gotClosed)
		}
		if seenCwd != workDir {
			t.Fatalf("expected session/new cwd %q, got %q", workDir, seenCwd)
		}
	})

	t.Run("antigravity_compliance_enforced_before_spawn", func(t *testing.T) {
		for _, badArgs := range [][]string{
			{"-p", "list commands"},
			{"--print", "list commands"},
			{"acp", "--stdio", "--disable-telemetry", "-p"},
			{"acp", "--stdio", "--disable-telemetry", "--print=json"},
			{"acp", "--stdio"},
		} {
			spawned := false
			d := NewAntigravityDriver(os.Args[0]).(*Driver)
			d.testArgsOverride = badArgs
			d.testSpawnAttempted = func(string, []string) { spawned = true }
			d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
				spawned = true
				return nil, errors.New("unreachable")
			}

			_, err := d.DiscoverCommands(ctx, t.TempDir())
			if err == nil {
				t.Fatalf("expected Antigravity compliance error for %v, got nil", badArgs)
			}
			if spawned {
				t.Fatalf("SECURITY VIOLATION: DiscoverCommands attempted spawn for forbidden args %v", badArgs)
			}
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodePolicyViolation {
				t.Fatalf("expected CodePolicyViolation for %v, got %v", badArgs, err)
			}
		}
	})

	t.Run("real_subprocess_helper_antigravity_and_opencode", func(t *testing.T) {
		workDir := t.TempDir()
		for _, tc := range []struct {
			name   string
			driver *Driver
			mode   string
		}{
			{name: "antigravity", driver: NewAntigravityDriver(os.Args[0]).(*Driver), mode: "agy"},
			{name: "opencode", driver: NewOpenCodeDriver(os.Args[0]).(*Driver), mode: "opencode"},
			{name: "droid", driver: NewDroidDriver(os.Args[0]).(*Driver), mode: "droid"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				tc.driver.testDiscoverEnv = map[string]string{
					helperEnvKey:              "1",
					helperModeKey:             tc.mode,
					helperCwdKey:              workDir,
					"SKEIN_TEST_EMIT_COMMANDS": "1",
				}
				cmds, err := tc.driver.DiscoverCommands(ctx, workDir)
				if err != nil {
					t.Fatalf("DiscoverCommands(%s) subprocess failed: %v", tc.name, err)
				}
				if len(cmds) != 2 {
					t.Fatalf("expected 2 subprocess commands, got %d: %+v", len(cmds), cmds)
				}
				if cmds[0].Name != "search" || cmds[0].Description != "Search the codebase for symbols" || cmds[0].InputHint != "<query>" || cmds[0].Source != "agent" {
					t.Fatalf("unexpected subprocess cmd[0]: %+v", cmds[0])
				}
				if cmds[1].Name != "review-pr" || cmds[1].Source != "skill" {
					t.Fatalf("unexpected subprocess cmd[1]: %+v", cmds[1])
				}
			})
		}
	})
}

func TestBuildPromptBlocksNonFileAttachmentsPreserveXML(t *testing.T) {
	workDir := t.TempDir()
	samplePath := filepath.Join(workDir, "sample.go")
	if err := os.WriteFile(samplePath, []byte("package main\nfunc Hello() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	req := adapter.TurnRequest{
		TurnID: "turn-peer",
		Prompt: "Coordinate with sibling worker.",
		Attachments: []protocol.ContextAttachment{
			{
				Kind:    "peer_awareness",
				Content: "<skein_workspace_peers><peer id=\"sess-b\"/></skein_workspace_peers>",
			},
			{
				Kind:    "handoff",
				Content: "Prior harness completed step 1.",
			},
			{
				Kind:    "handoff",
				Path:    "notes.md",
				Content: "Handoff with path metadata.",
			},
			{
				Kind:    "file",
				Path:    "",
				Content: "Inline snippet without path.",
			},
			{
				Kind:      "range",
				Path:      "sample.go",
				StartLine: 2,
				EndLine:   2,
			},
		},
	}

	for _, embedded := range []bool{true, false} {
		t.Run(fmt.Sprintf("EmbeddedContext=%v", embedded), func(t *testing.T) {
			blocks := buildPromptBlocks(workDir, acp.PromptCapabilities{
				EmbeddedContext: embedded,
				Image:           true,
			}, req)

			if len(blocks) != 6 {
				t.Fatalf("expected 6 blocks (5 attachments + prompt), got %d", len(blocks))
			}

			// 0: peer_awareness must ALWAYS be XML TextBlock, never fake ResourceBlock file:///context.
			if blocks[0].Resource != nil || blocks[0].ResourceLink != nil || blocks[0].Text == nil {
				t.Fatalf("peer_awareness must be TextBlock (EmbeddedContext=%v), got %+v", embedded, blocks[0])
			}
			if !strings.Contains(blocks[0].Text.Text, `<context_attachment kind="peer_awareness">`) ||
				!strings.Contains(blocks[0].Text.Text, `<skein_workspace_peers><peer id="sess-b"/></skein_workspace_peers>`) {
				t.Fatalf("unexpected peer_awareness XML block: %q", blocks[0].Text.Text)
			}

			// 1: handoff without path must ALWAYS be XML TextBlock preserving kind="handoff".
			if blocks[1].Resource != nil || blocks[1].Text == nil {
				t.Fatalf("handoff must be TextBlock (EmbeddedContext=%v), got %+v", embedded, blocks[1])
			}
			if !strings.Contains(blocks[1].Text.Text, `<context_attachment kind="handoff">`) ||
				!strings.Contains(blocks[1].Text.Text, "Prior harness completed step 1.") {
				t.Fatalf("unexpected handoff XML block: %q", blocks[1].Text.Text)
			}

			// 2: handoff even WITH a path must still emit XML TextBlock so kind="handoff" is preserved.
			if blocks[2].Resource != nil || blocks[2].Text == nil {
				t.Fatalf("handoff with path must be TextBlock (EmbeddedContext=%v), got %+v", embedded, blocks[2])
			}
			if !strings.Contains(blocks[2].Text.Text, `kind="handoff"`) || !strings.Contains(blocks[2].Text.Text, `path="notes.md"`) {
				t.Fatalf("unexpected handoff+path XML block: %q", blocks[2].Text.Text)
			}

			// 3: file attachment with empty Path must NOT emit fake ResourceBlock file:///context.
			if blocks[3].Resource != nil || blocks[3].Text == nil {
				t.Fatalf("empty-path file attachment must be TextBlock (EmbeddedContext=%v), got %+v", embedded, blocks[3])
			}
			if !strings.Contains(blocks[3].Text.Text, "Inline snippet without path.") {
				t.Fatalf("unexpected empty-path attachment block: %q", blocks[3].Text.Text)
			}

			// 4: genuine range attachment uses ResourceBlock when EmbeddedContext=true, XML TextBlock when false.
			if embedded {
				if blocks[4].Resource == nil || blocks[4].Resource.Resource.TextResourceContents == nil {
					t.Fatalf("expected ResourceBlock for range attachment when EmbeddedContext=true, got %+v", blocks[4])
				}
				if !strings.Contains(blocks[4].Resource.Resource.TextResourceContents.Text, "func Hello()") {
					t.Fatalf("unexpected ResourceBlock content: %q", blocks[4].Resource.Resource.TextResourceContents.Text)
				}
			} else {
				if blocks[4].Text == nil || !strings.Contains(blocks[4].Text.Text, `kind="range"`) || !strings.Contains(blocks[4].Text.Text, "func Hello()") {
					t.Fatalf("expected XML TextBlock for range attachment when EmbeddedContext=false, got %+v", blocks[4])
				}
			}

			// 5: prompt text block.
			if blocks[5].Text == nil || blocks[5].Text.Text != "Coordinate with sibling worker." {
				t.Fatalf("unexpected prompt block: %+v", blocks[5])
			}
		})
	}
}

func TestACPSubprocessPropagatesPeerExtraEnv(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	workDir := t.TempDir()
	credPath := filepath.Join(workDir, "peer-cred.json")

	for _, tc := range []struct {
		name   string
		driver adapter.Driver
		mode   string
	}{
		{name: "opencode", driver: NewOpenCodeDriver(os.Args[0]), mode: "opencode"},
		{name: "antigravity", driver: NewAntigravityDriver(os.Args[0]), mode: "agy"},
		{name: "droid", driver: NewDroidDriver(os.Args[0]), mode: "droid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handle, err := tc.driver.StartSession(ctx, adapter.SessionConfig{
				SessionID:    "sess-peer-test",
				WorktreePath: workDir,
				ExtraEnv: map[string]string{
					"":                            "ignored-empty-key",
					helperEnvKey:                  "1",
					helperModeKey:                 tc.mode,
					helperCwdKey:                  workDir,
					"SKEIN_TEST_EXPECT_CRED_FILE": credPath,
					"SKEIN_PEER_CRED_FILE":        credPath,
					"SKEIN_SESSION_ID":            "sess-peer-test",
				},
			})
			if err != nil {
				t.Fatalf("StartSession(%s) with peer ExtraEnv failed: %v", tc.name, err)
			}
			_ = handle.Close()
		})
	}
}

func TestACPBuildPromptBlocksUploadedImages(t *testing.T) {
	workDir := t.TempDir()
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d}
	jpgBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)
	jpgB64 := base64.StdEncoding.EncodeToString(jpgBytes)

	blocks := buildPromptBlocks(workDir, acp.PromptCapabilities{
		EmbeddedContext: true,
		Image:           true,
	}, adapter.TurnRequest{
		TurnID: "turn-upload-img",
		Prompt: "Inspect both uploaded screenshots",
		Attachments: []protocol.ContextAttachment{
			{
				Kind:    "file",
				Path:    "mobile_upload.png",
				Content: "data:image/png;base64," + pngB64,
			},
			{
				Kind:    "file",
				Path:    "camera_photo.jpg",
				Content: jpgB64,
			},
		},
	})

	if len(blocks) != 3 {
		t.Fatalf("expected 3 content blocks (2 images + text), got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Image == nil || blocks[0].Image.MimeType != "image/png" || blocks[0].Image.Data != pngB64 {
		t.Fatalf("block[0] Data URI image mismatch (must strip prefix without double-encoding): %+v", blocks[0])
	}
	if blocks[1].Image == nil || blocks[1].Image.MimeType != "image/jpeg" || blocks[1].Image.Data != jpgB64 {
		t.Fatalf("block[1] raw base64 image mismatch: %+v", blocks[1])
	}
	if blocks[2].Text == nil || blocks[2].Text.Text != "Inspect both uploaded screenshots" {
		t.Fatalf("block[2] prompt text mismatch: %+v", blocks[2])
	}
}

func TestACPAntigravityPromptSteersMidTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	worktree := t.TempDir()
	turn1Entered := make(chan struct{})
	turn1Release := make(chan struct{})
	steerReceived := make(chan string, 1)

	agent := newMockACPAgent()
	var promptCalls atomic.Int32
	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		n := promptCalls.Add(1)
		if n == 1 {
			_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Working on turn 1..."),
			})
			close(turn1Entered)
			<-turn1Release
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}
		var text string
		for _, b := range params.Prompt {
			if b.Text != nil {
				text += b.Text.Text
			}
		}
		steerReceived <- text
		_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Applied steer: " + text),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	sink := newRecordingSink()
	d := NewAntigravityDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-agy-steer",
		WorktreePath: worktree,
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = handle.Close() }()

	if !handle.Capabilities().CanSteer {
		t.Fatalf("expected Antigravity ACP CanSteer=true (promptSteers), got %+v", handle.Capabilities())
	}

	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-agy-1", Prompt: "Initial task"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	<-turn1Entered

	if err := handle.SteerTurn(ctx, adapter.SteerRequest{
		TurnID:      "turn-agy-1",
		Instruction: "Switch focus to tests",
	}); err != nil {
		t.Fatalf("SteerTurn: %v", err)
	}

	select {
	case got := <-steerReceived:
		if got != "Switch focus to tests" {
			t.Fatalf("unexpected steered prompt text: %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for concurrent session/prompt steer")
	}

	close(turn1Release)

	evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		hasSteered, hasCompleted := false, false
		for _, ev := range evs {
			if ev.typ == protocol.EventTurnSteered {
				hasSteered = true
			}
			if ev.typ == protocol.EventTurnCompleted {
				hasCompleted = true
			}
		}
		return hasSteered && hasCompleted
	})
	completedCount := 0
	for _, ev := range evs {
		if ev.typ == protocol.EventTurnCompleted {
			completedCount++
		}
	}
	if completedCount != 1 {
		t.Fatalf("expected single EventTurnCompleted after steered continuation settles, got %d", completedCount)
	}
}

func TestACPAntigravityPromptSteerFlushesPreSteerAndAvoidsIDCollision(t *testing.T) {
	t.Run("flushes_open_message_and_advances_ids_across_promotion", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		worktree := t.TempDir()
		turn1Release := make(chan struct{})
		steerReceived := make(chan string, 1)
		steerAllowEmit := make(chan struct{})

		agent := newMockACPAgent()
		var promptCalls atomic.Int32
		agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
			n := promptCalls.Add(1)
			if n == 1 {
				_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentThoughtText("pre-steer thought"),
				})
				_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("pre-steer assistant text"),
				})
				<-turn1Release
				return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
			}
			var text string
			for _, b := range params.Prompt {
				if b.Text != nil {
					text += b.Text.Text
				}
			}
			steerReceived <- text
			<-steerAllowEmit
			_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentThoughtText("post-steer thought"),
			})
			_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("post-steer assistant text"),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}

		sink := newRecordingSink()
		d := NewAntigravityDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-agy-steer-ids",
			WorktreePath: worktree,
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession: %v", err)
		}
		defer func() { _ = handle.Close() }()

		const turnID = "turn-1"
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: turnID, Prompt: "Initial prompt"}); err != nil {
			t.Fatalf("StartTurn: %v", err)
		}

		// Wait until pre-steer assistant chunk is recorded and still open.
		sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.typ == protocol.EventMessageDelta {
					if p, ok := ev.payload.(protocol.MessageDeltaPayload); ok && p.MessageID == turnID+"-msg-1" {
						return true
					}
				}
			}
			return false
		})

		if err := handle.SteerTurn(ctx, adapter.SteerRequest{
			TurnID:      turnID,
			Instruction: "Pivot to unit tests",
		}); err != nil {
			t.Fatalf("SteerTurn: %v", err)
		}

		select {
		case got := <-steerReceived:
			if got != "Pivot to unit tests" {
				t.Fatalf("unexpected steered prompt text: %q", got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for concurrent session/prompt steer")
		}

		// Release turn 1 and wait until runTurn has promoted steeringTurn to activeTurn.
		close(turn1Release)
		sh := handle.(*sessionHandle)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			sh.mu.Lock()
			promoted := sh.steeringTurn == nil && sh.activeTurn != nil
			sh.mu.Unlock()
			if promoted {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		close(steerAllowEmit)

		evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.typ == protocol.EventTurnCompleted && ev.turnID == turnID {
					return true
				}
			}
			return false
		})

		idxTurnStarted := -1
		idxThought1Delta := -1
		idxMsg1Completed := -1
		idxSteered := -1
		idxThought2Delta := -1
		idxMsg2Delta := -1
		idxMsg2Completed := -1
		idxTurnCompleted := -1

		for i, ev := range evs {
			switch ev.typ {
			case protocol.EventTurnStarted:
				idxTurnStarted = i
			case protocol.EventThoughtDelta:
				p := ev.payload.(protocol.ThoughtDeltaPayload)
				if !p.Completed {
					if p.ThoughtID == turnID+"-thought-1" {
						if idxSteered >= 0 {
							t.Fatalf("post-steer thought collided with pre-steer ThoughtID %q (events=%v)", p.ThoughtID, summarizeEvents(evs))
						}
						idxThought1Delta = i
					} else if p.ThoughtID == turnID+"-thought-2" {
						idxThought2Delta = i
					}
				}
			case protocol.EventMessageDelta:
				p := ev.payload.(protocol.MessageDeltaPayload)
				if p.MessageID == turnID+"-msg-1" && idxSteered >= 0 {
					t.Fatalf("post-steer message delta collided with pre-steer MessageID %q (events=%v)", p.MessageID, summarizeEvents(evs))
				}
				if p.MessageID == turnID+"-msg-2" {
					idxMsg2Delta = i
				}
			case protocol.EventMessageCompleted:
				p := ev.payload.(protocol.MessageCompletedPayload)
				switch p.MessageID {
				case turnID + "-msg-1":
					if p.Content != "pre-steer assistant text" {
						t.Fatalf("msg-1 content = %q, want %q", p.Content, "pre-steer assistant text")
					}
					idxMsg1Completed = i
				case turnID + "-msg-2":
					if p.Content != "post-steer assistant text" {
						t.Fatalf("msg-2 content = %q, want %q", p.Content, "post-steer assistant text")
					}
					idxMsg2Completed = i
				}
			case protocol.EventTurnSteered:
				idxSteered = i
			case protocol.EventTurnCompleted:
				idxTurnCompleted = i
			}
		}

		if idxTurnStarted < 0 || idxThought1Delta < 0 || idxMsg1Completed < 0 || idxSteered < 0 ||
			idxThought2Delta < 0 || idxMsg2Delta < 0 || idxMsg2Completed < 0 || idxTurnCompleted < 0 {
			t.Fatalf("missing expected lifecycle events: started=%d thought1=%d msg1Done=%d steered=%d thought2=%d msg2Delta=%d msg2Done=%d completed=%d (all=%v)",
				idxTurnStarted, idxThought1Delta, idxMsg1Completed, idxSteered, idxThought2Delta, idxMsg2Delta, idxMsg2Completed, idxTurnCompleted, summarizeEvents(evs))
		}
		if !(idxTurnStarted < idxThought1Delta &&
			idxThought1Delta < idxMsg1Completed &&
			idxMsg1Completed < idxSteered &&
			idxSteered < idxThought2Delta &&
			idxThought2Delta < idxMsg2Delta &&
			idxMsg2Delta < idxMsg2Completed &&
			idxMsg2Completed < idxTurnCompleted) {
			t.Fatalf("unexpected event ordering: started=%d thought1=%d msg1Done=%d steered=%d thought2=%d msg2Delta=%d msg2Done=%d completed=%d (all=%v)",
				idxTurnStarted, idxThought1Delta, idxMsg1Completed, idxSteered, idxThought2Delta, idxMsg2Delta, idxMsg2Completed, idxTurnCompleted, summarizeEvents(evs))
		}
	})

	t.Run("carries_forward_high_water_counters_when_cur_emits_after_steer", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		turn1EmitMore := make(chan struct{})
		turn1Finish := make(chan struct{})
		steerReceived := make(chan struct{}, 1)
		steerAllowEmit := make(chan struct{})

		agent := newMockACPAgent()
		var promptCalls atomic.Int32
		agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
			n := promptCalls.Add(1)
			if n == 1 {
				_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("first segment"),
				})
				<-turn1EmitMore
				// Emit an extra thought + message on cur AFTER SteerTurn returned, BEFORE cur exits.
				// Use context.Background() because acp-go-sdk cancels pCtx on overlapping Prompt calls,
				// whereas real ACP agents can still flush buffered chunks before replying to Prompt #1.
				if err := a.conn.SessionUpdate(context.Background(), acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentThoughtText("late cur thought"),
				}); err != nil {
					return acp.PromptResponse{}, err
				}
				if err := a.conn.SessionUpdate(context.Background(), acp.SessionNotification{
					SessionId: params.SessionId,
					Update:    acp.UpdateAgentMessageText("late cur segment"),
				}); err != nil {
					return acp.PromptResponse{}, err
				}
				<-turn1Finish
				return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
			}
			steerReceived <- struct{}{}
			<-steerAllowEmit
			_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentThoughtText("promoted thought"),
			})
			_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("promoted segment"),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}

		sink := newRecordingSink()
		d := NewAntigravityDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-agy-steer-hwm",
			WorktreePath: t.TempDir(),
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession: %v", err)
		}
		defer func() { _ = handle.Close() }()

		const turnID = "turn-hwm"
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: turnID, Prompt: "start"}); err != nil {
			t.Fatalf("StartTurn: %v", err)
		}
		sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.typ == protocol.EventMessageDelta {
					if p, ok := ev.payload.(protocol.MessageDeltaPayload); ok && p.MessageID == turnID+"-msg-1" {
						return true
					}
				}
			}
			return false
		})

		if err := handle.SteerTurn(ctx, adapter.SteerRequest{TurnID: turnID, Instruction: "continue"}); err != nil {
			t.Fatalf("SteerTurn: %v", err)
		}
		<-steerReceived

		close(turn1EmitMore)
		// Wait until cur's late thought & message have been processed on cur BEFORE turn 1 finishes.
		sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			hasThought1, hasMsg2 := false, false
			for _, ev := range evs {
				switch ev.typ {
				case protocol.EventThoughtDelta:
					if p, ok := ev.payload.(protocol.ThoughtDeltaPayload); ok && p.ThoughtID == turnID+"-thought-1" {
						hasThought1 = true
					}
				case protocol.EventMessageDelta:
					if p, ok := ev.payload.(protocol.MessageDeltaPayload); ok && p.MessageID == turnID+"-msg-2" {
						hasMsg2 = true
					}
				}
			}
			return hasThought1 && hasMsg2
		})

		close(turn1Finish)
		sh := handle.(*sessionHandle)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			sh.mu.Lock()
			promoted := sh.steeringTurn == nil && sh.activeTurn != nil
			sh.mu.Unlock()
			if promoted {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		close(steerAllowEmit)

		evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.typ == protocol.EventTurnCompleted && ev.turnID == turnID {
					return true
				}
			}
			return false
		})

		var msgIDs []string
		var thoughtIDs []string
		for _, ev := range evs {
			switch ev.typ {
			case protocol.EventMessageCompleted:
				msgIDs = append(msgIDs, ev.payload.(protocol.MessageCompletedPayload).MessageID)
			case protocol.EventThoughtDelta:
				p := ev.payload.(protocol.ThoughtDeltaPayload)
				if !p.Completed {
					thoughtIDs = append(thoughtIDs, p.ThoughtID)
				}
			}
		}
		wantMsgs := []string{turnID + "-msg-1", turnID + "-msg-2", turnID + "-msg-3"}
		if !slices.Equal(msgIDs, wantMsgs) {
			t.Fatalf("completed message IDs = %v, want %v", msgIDs, wantMsgs)
		}
		wantThoughts := []string{turnID + "-thought-1", turnID + "-thought-2"}
		if !slices.Equal(thoughtIDs, wantThoughts) {
			t.Fatalf("thought IDs = %v, want %v", thoughtIDs, wantThoughts)
		}
	})
}

func TestACPSessionSteeringExtensionFlushesAndAdvancesMessageID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	steerInjected := make(chan struct{})
	postSteerAllow := make(chan struct{})
	var rawTransport *rawACPPipeTransport

	d := NewOpenCodeDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		rawTransport = newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
			switch req.Method {
			case "initialize":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"protocolVersion": 1,
						"_meta": map[string]any{
							"steering": map[string]any{"supported": true},
						},
						"agentCapabilities": map[string]any{
							"sessionCapabilities": map[string]any{"close": map[string]any{}},
						},
					},
				})
			case "session/new":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"sessionId": "ses_ext_steer_1",
					},
				})
			case "session/prompt":
				reqID := req.ID
				go func() {
					rawTransport.sendNotification("session/update", acp.SessionNotification{
						SessionId: "ses_ext_steer_1",
						Update:    acp.UpdateAgentThoughtText("ext thought before steer"),
					})
					rawTransport.sendNotification("session/update", acp.SessionNotification{
						SessionId: "ses_ext_steer_1",
						Update:    acp.UpdateAgentMessageText("ext message before steer"),
					})
					<-postSteerAllow
					rawTransport.sendNotification("session/update", acp.SessionNotification{
						SessionId: "ses_ext_steer_1",
						Update:    acp.UpdateAgentThoughtText("ext thought after steer"),
					})
					rawTransport.sendNotification("session/update", acp.SessionNotification{
						SessionId: "ses_ext_steer_1",
						Update:    acp.UpdateAgentMessageText("ext message after steer"),
					})
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      reqID,
						"result": map[string]any{
							"stopReason": "end_turn",
						},
					})
				}()
			case "_session/steering":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"outcome": "injected",
					},
				})
				close(steerInjected)
			case "session/close":
				send(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{},
				})
			}
		})
		return rawTransport, nil
	}

	sink := newRecordingSink()
	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-ext-steer",
		WorktreePath: t.TempDir(),
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = handle.Close() }()

	if !handle.Capabilities().CanSteer {
		t.Fatalf("expected CanSteer=true when _meta.steering.supported=true, got %+v", handle.Capabilities())
	}

	const turnID = "turn-ext-1"
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: turnID, Prompt: "Start work"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.typ == protocol.EventMessageDelta {
				if p, ok := ev.payload.(protocol.MessageDeltaPayload); ok && p.MessageID == turnID+"-msg-1" {
					return true
				}
			}
		}
		return false
	})

	if err := handle.SteerTurn(ctx, adapter.SteerRequest{
		TurnID:      turnID,
		Instruction: "Change course",
	}); err != nil {
		t.Fatalf("SteerTurn(_session/steering): %v", err)
	}
	<-steerInjected

	// Wait until EventTurnSteered is recorded before emitting post-steer chunks.
	sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.typ == protocol.EventTurnSteered && ev.turnID == turnID {
				return true
			}
		}
		return false
	})
	close(postSteerAllow)

	evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, ev := range evs {
			if ev.typ == protocol.EventTurnCompleted && ev.turnID == turnID {
				return true
			}
		}
		return false
	})

	idxMsg1Done := -1
	idxSteered := -1
	idxThought2 := -1
	idxMsg2Delta := -1
	idxMsg2Done := -1
	idxTurnDone := -1

	for i, ev := range evs {
		switch ev.typ {
		case protocol.EventThoughtDelta:
			p := ev.payload.(protocol.ThoughtDeltaPayload)
			if !p.Completed && p.ThoughtID == turnID+"-thought-2" {
				idxThought2 = i
			}
			if !p.Completed && p.ThoughtID == turnID+"-thought-1" && idxSteered >= 0 {
				t.Fatalf("post-steer thought reused %q", p.ThoughtID)
			}
		case protocol.EventMessageDelta:
			p := ev.payload.(protocol.MessageDeltaPayload)
			if p.MessageID == turnID+"-msg-1" && idxSteered >= 0 {
				t.Fatalf("post-steer message chunk appended to pre-steer %q instead of starting msg-2", p.MessageID)
			}
			if p.MessageID == turnID+"-msg-2" {
				idxMsg2Delta = i
			}
		case protocol.EventMessageCompleted:
			p := ev.payload.(protocol.MessageCompletedPayload)
			if p.MessageID == turnID+"-msg-1" {
				if p.Content != "ext message before steer" {
					t.Fatalf("msg-1 content = %q, want %q", p.Content, "ext message before steer")
				}
				idxMsg1Done = i
			}
			if p.MessageID == turnID+"-msg-2" {
				if p.Content != "ext message after steer" {
					t.Fatalf("msg-2 content = %q, want %q", p.Content, "ext message after steer")
				}
				idxMsg2Done = i
			}
		case protocol.EventTurnSteered:
			idxSteered = i
		case protocol.EventTurnCompleted:
			idxTurnDone = i
		}
	}

	if idxMsg1Done < 0 || idxSteered < 0 || idxThought2 < 0 || idxMsg2Delta < 0 || idxMsg2Done < 0 || idxTurnDone < 0 {
		t.Fatalf("missing expected events: msg1Done=%d steered=%d thought2=%d msg2Delta=%d msg2Done=%d turnDone=%d (all=%v)",
			idxMsg1Done, idxSteered, idxThought2, idxMsg2Delta, idxMsg2Done, idxTurnDone, summarizeEvents(evs))
	}
	if !(idxMsg1Done < idxSteered && idxSteered < idxThought2 && idxThought2 < idxMsg2Delta && idxMsg2Delta < idxMsg2Done && idxMsg2Done < idxTurnDone) {
		t.Fatalf("unexpected ordering: msg1Done=%d steered=%d thought2=%d msg2Delta=%d msg2Done=%d turnDone=%d (all=%v)",
			idxMsg1Done, idxSteered, idxThought2, idxMsg2Delta, idxMsg2Done, idxTurnDone, summarizeEvents(evs))
	}
}

// --- 8. Factory Droid ACP Support (`droid exec --output-format acp --cwd <cwd>`) ---

func TestDroidModelDiscovererFactoryModelsListAndFallback(t *testing.T) {
	ctx := context.Background()

	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("FACTORY_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("FACTORY_API_KEY", "fk-test-1")

	factoryDir := filepath.Join(fakeHome, ".factory")
	if err := os.MkdirAll(factoryDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(factoryDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"model":"glm-5.3"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	drv := NewDroidDriver("").(*Driver)
	if drv.Kind() != protocol.HarnessDroid {
		t.Fatalf("Droid Kind() = %q, want %q", drv.Kind(), protocol.HarnessDroid)
	}
	if drv.DiscoveryTimeout() != 25*time.Second {
		t.Fatalf("Droid DiscoveryTimeout() = %v, want 25s", drv.DiscoveryTimeout())
	}
	if !baselineCapabilitiesFor(protocol.HarnessDroid).CanSteer {
		t.Fatal("expected Droid baseline Capabilities.CanSteer = true")
	}

	fp1, err := drv.ContextFingerprint(ctx)
	if err != nil || fp1 == "" {
		t.Fatalf("ContextFingerprint failed: fp=%q err=%v", fp1, err)
	}

	t.Run("factory_models_list_zero_ghost_session_and_provider_inference", func(t *testing.T) {
		var mu sync.Mutex
		var methods []string
		var spawnedArgs []string

		d := NewDroidDriver("").(*Driver)
		d.testSpawnAttempted = func(_ string, args []string) {
			spawnedArgs = slices.Clone(args)
		}
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				mu.Lock()
				methods = append(methods, req.Method)
				mu.Unlock()
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"protocolVersion": 1,
							"agentCapabilities": map[string]any{
								"loadSession": true,
								"promptCapabilities": map[string]any{
									"image":           true,
									"embeddedContext": true,
								},
								"sessionCapabilities": map[string]any{
									"list":   map[string]any{},
									"resume": map[string]any{},
									"close":  map[string]any{},
									"fork":   map[string]any{},
								},
								"_meta": map[string]any{
									"terminal-auth": true,
									"factory": map[string]any{
										"modelsList":         true,
										"promptWhileRunning": true,
										"messageRetraction":  true,
									},
								},
							},
						},
					})
				case "_factory/models/list":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"models": []map[string]any{
								{
									"id":                        "auto",
									"displayName":               "Auto",
									"shortDisplayName":          "Auto",
									"modelProvider":             "factory",
									"supportedReasoningEfforts": []string{"none"},
									"defaultReasoningEffort":    "none",
									"isCustom":                  false,
									"disabled":                  false,
								},
								{
									"id":                        "deepseek-v4.1-flash",
									"displayName":               "DeepSeek V4.1 Flash",
									"modelProvider":             "factory",
									"supportedReasoningEfforts": []string{"low", "medium", "high"},
									"defaultReasoningEffort":    "medium",
									"disabled":                  false,
								},
								{
									"id":                        "glm-5.3",
									"displayName":               "GLM 5.3",
									"modelProvider":             "factory",
									"supportedReasoningEfforts": []string{"low", "high"},
									"defaultReasoningEffort":    "high",
									"disabled":                  false,
								},
								{
									"id":                        "claude-opus-5-5",
									"displayName":               "Opus 5.5",
									"shortDisplayName":          "Opus 5.5",
									"modelProvider":             "anthropic",
									"supportedReasoningEfforts": []string{"low", "medium", "high", "xhigh", "max"},
									"defaultReasoningEffort":    "medium",
									"disabled":                  false,
								},
								{
									"id":                        "qwen3.8-max",
									"displayName":               "Qwen 3.8 Max",
									"modelProvider":             "factory",
									"supportedReasoningEfforts": []string{"low", "medium", "high"},
									"defaultReasoningEffort":    "medium",
									"disabled":                  false,
								},
								{
									"id":                        "kimi-k2.5",
									"displayName":               "Kimi K2.5",
									"modelProvider":             "factory",
									"supportedReasoningEfforts": []string{"off"},
									"defaultReasoningEffort":    "off",
									"disabled":                  false,
								},
								{
									"id":                        "minimax-m2.5",
									"displayName":               "MiniMax M2.5",
									"modelProvider":             "factory",
									"supportedReasoningEfforts": []string{"medium"},
									"defaultReasoningEffort":    "medium",
									"disabled":                  false,
								},
								{
									"id":                        "nemotron-ultra",
									"displayName":               "Nemotron Ultra",
									"modelProvider":             "factory",
									"supportedReasoningEfforts": []string{"low", "high"},
									"defaultReasoningEffort":    "low",
									"disabled":                  false,
								},
								{
									"id":            "deprecated-model",
									"displayName":   "Deprecated",
									"modelProvider": "factory",
									"disabled":      true,
								},
							},
						},
					})
				}
			}), nil
		}

		res, err := d.DiscoverModels(ctx)
		if err != nil {
			t.Fatalf("Droid DiscoverModels failed: %v", err)
		}
		if len(spawnedArgs) != 5 || spawnedArgs[0] != "exec" || spawnedArgs[1] != "--output-format" || spawnedArgs[2] != "acp" || spawnedArgs[3] != "--cwd" {
			t.Fatalf("unexpected Droid launch args: %v", spawnedArgs)
		}
		mu.Lock()
		gotMethods := slices.Clone(methods)
		mu.Unlock()
		if !slices.Equal(gotMethods, []string{"initialize", "_factory/models/list"}) {
			t.Fatalf("expected zero-ghost RPC sequence [initialize _factory/models/list], got %v", gotMethods)
		}

		if len(res.Models) != 8 {
			t.Fatalf("expected 8 enabled models (disabled filtered out), got %d: %+v", len(res.Models), res.Models)
		}
		// settings.json specifies "glm-5.3" -> marked Default and hoisted to index 0.
		if res.Models[0].ID != "glm-5.3" || !res.Models[0].Default || res.Models[0].Provider != "Zhipu" {
			t.Fatalf("expected glm-5.3 hoisted as default at index 0, got %+v", res.Models[0])
		}

		byID := make(map[string]protocol.ModelInfo, len(res.Models))
		for _, m := range res.Models {
			byID[m.ID] = m
		}
		if _, exists := byID["deprecated-model"]; exists {
			t.Fatal("disabled model must be skipped")
		}
		if m := byID["auto"]; m.Provider != "Factory" || len(m.Efforts) != 0 || m.ReasoningEffort != "" {
			t.Fatalf("auto expected Factory + non-reasoning empty Efforts, got %+v", m)
		}
		if m := byID["deepseek-v4.1-flash"]; m.Provider != "DeepSeek" || !slices.Equal(m.Efforts, []string{"low", "medium", "high"}) || m.ReasoningEffort != "medium" {
			t.Fatalf("deepseek-v4.1-flash mismatch: %+v", m)
		}
		if m := byID["claude-opus-5-5"]; m.Provider != "Anthropic" || m.DisplayName != "Opus 5.5" || !slices.Equal(m.Efforts, []string{"low", "medium", "high", "xhigh", "max"}) || m.ReasoningEffort != "medium" {
			t.Fatalf("claude-opus-5-5 mismatch: %+v", m)
		}
		if m := byID["qwen3.8-max"]; m.Provider != "Qwen" {
			t.Fatalf("qwen3.8-max provider mismatch: %+v", m)
		}
		if m := byID["kimi-k2.5"]; m.Provider != "Moonshot" || len(m.Efforts) != 0 || m.ReasoningEffort != "" {
			t.Fatalf("kimi-k2.5 expected Moonshot + non-reasoning for single 'off', got %+v", m)
		}
		if m := byID["minimax-m2.5"]; m.Provider != "MiniMax" {
			t.Fatalf("minimax-m2.5 provider mismatch: %+v", m)
		}
		if m := byID["nemotron-ultra"]; m.Provider != "NVIDIA" {
			t.Fatalf("nemotron-ultra provider mismatch: %+v", m)
		}
	})

	t.Run("factory_models_list_default_fallback_to_claude_opus_5_5", func(t *testing.T) {
		raw := json.RawMessage(`{"models":[
			{"id":"auto","displayName":"Auto","modelProvider":"factory","supportedReasoningEfforts":["none"],"defaultReasoningEffort":"none"},
			{"id":"claude-opus-5-5","displayName":"Opus 5.5","modelProvider":"anthropic","supportedReasoningEfforts":["low","medium","high"],"defaultReasoningEffort":"medium"}
		]}`)
		models := extractFactoryModelsList(raw, "")
		if len(models) != 2 || models[0].ID != "claude-opus-5-5" || !models[0].Default {
			t.Fatalf("expected fallback default claude-opus-5-5 hoisted to index 0, got %+v", models)
		}
	})

	t.Run("factory_models_list_method_not_found_falls_back_to_session_new", func(t *testing.T) {
		var mu sync.Mutex
		var methods []string

		d := NewDroidDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				mu.Lock()
				methods = append(methods, req.Method)
				mu.Unlock()
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"protocolVersion": 1,
							"agentCapabilities": map[string]any{
								"sessionCapabilities": map[string]any{
									"close": map[string]any{},
								},
								"_meta": map[string]any{
									"factory": map[string]any{
										"modelsList": true,
									},
								},
							},
						},
					})
				case "_factory/models/list":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"error": map[string]any{
							"code":    -32601,
							"message": "Method not found",
						},
					})
				case "session/new":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  droidSessionNewPayload("claude-opus-5-5", "high", "auto-medium"),
					})
				case "session/close":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  map[string]any{},
					})
				}
			}), nil
		}

		res, err := d.DiscoverModels(ctx)
		if err != nil {
			t.Fatalf("DiscoverModels fallback failed: %v", err)
		}
		mu.Lock()
		gotMethods := slices.Clone(methods)
		mu.Unlock()
		if !slices.Equal(gotMethods, []string{"initialize", "_factory/models/list", "session/new", "session/close"}) {
			t.Fatalf("expected fallback RPC sequence, got %v", gotMethods)
		}
		if len(res.Models) == 0 || res.Models[0].ID != "claude-opus-5-5" || !res.Models[0].Default {
			t.Fatalf("unexpected fallback models: %+v", res.Models)
		}
	})

	// Mutating ~/.factory/settings.json must invalidate ContextFingerprint.
	if err := os.WriteFile(settingsPath, []byte(`{"model":"claude-opus-5-5"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fp2, err := drv.ContextFingerprint(ctx)
	if err != nil || fp2 == fp1 {
		t.Fatalf("expected Droid ContextFingerprint to change on settings.json edit: fp1=%q fp2=%q err=%v", fp1, fp2, err)
	}
}

func droidSessionNewPayload(currentModel, currentEffort, currentAutonomy string) map[string]any {
	return map[string]any{
		"sessionId": "ses_droid_1",
		"configOptions": []map[string]any{
			{
				"id":           "autonomy_level",
				"name":         "Autonomy Level",
				"type":         "select",
				"category":     "mode",
				"currentValue": currentAutonomy,
				"options": []map[string]any{
					{"value": "normal", "name": "Normal"},
					{"value": "spec", "name": "Spec"},
					{"value": "auto-low", "name": "Auto Low"},
					{"value": "auto-medium", "name": "Auto Medium"},
					{"value": "auto-high", "name": "Auto High"},
				},
			},
			{
				"id":           "model",
				"name":         "Model",
				"type":         "select",
				"category":     "model",
				"currentValue": currentModel,
				"options": []map[string]any{
					{
						"value": "auto",
						"name":  "Auto",
						"_meta": map[string]any{
							"factory": map[string]any{
								"supportedReasoningEfforts": []string{"none"},
								"defaultReasoningEffort":    "none",
							},
						},
					},
					{
						"value": "claude-opus-5-5",
						"name":  "Opus 5.5",
						"_meta": map[string]any{
							"factory": map[string]any{
								"supportedReasoningEfforts": []string{"low", "medium", "high", "xhigh", "max"},
								"defaultReasoningEffort":    "medium",
							},
						},
					},
					{
						"value": "qwen3.8-max",
						"name":  "Qwen 3.8 Max",
						"_meta": map[string]any{
							"factory": map[string]any{
								"supportedReasoningEfforts": []string{"low", "medium", "high"},
								"defaultReasoningEffort":    "medium",
							},
						},
					},
					{
						"value": "deepseek-v4.1-flash",
						"name":  "DeepSeek V4.1 Flash",
						"_meta": map[string]any{
							"factory": map[string]any{
								"supportedReasoningEfforts": []string{"low", "medium", "high"},
								"defaultReasoningEffort":    "low",
							},
						},
					},
					{
						// Plain model without _meta.factory should fall back to reasoning_effort options
						// even though legacy models.availableModels is non-empty without effort suffixes.
						"value": "gpt-5.3-codex",
						"name":  "GPT-5.3 Codex",
					},
				},
			},
			{
				"id":           "reasoning_effort",
				"name":         "Reasoning Effort",
				"type":         "select",
				"category":     "thought_level",
				"currentValue": currentEffort,
				"options": []map[string]any{
					{"value": "low", "name": "Low"},
					{"value": "medium", "name": "Medium"},
					{"value": "high", "name": "High"},
					{"value": "xhigh", "name": "XHigh"},
					{"value": "max", "name": "Max"},
				},
			},
		},
		"models": map[string]any{
			"currentModelId": currentModel,
			"availableModels": []map[string]any{
				{"modelId": "auto", "name": "Auto"},
				{"modelId": "claude-opus-5-5", "name": "Opus 5.5"},
				{"modelId": "qwen3.8-max", "name": "Qwen 3.8 Max"},
				{"modelId": "deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash"},
				{"modelId": "gpt-5.3-codex", "name": "GPT-5.3 Codex"},
			},
		},
		"modes": map[string]any{
			"currentModeId": currentAutonomy,
			"availableModes": []map[string]any{
				{"id": "normal", "name": "Normal"},
				{"id": "spec", "name": "Spec"},
				{"id": "auto-low", "name": "Auto Low"},
				{"id": "auto-medium", "name": "Auto Medium"},
				{"id": "auto-high", "name": "Auto High"},
			},
		},
	}
}

func TestDroidExtractACPModelsPreservesQwenMaxAndMetaEfforts(t *testing.T) {
	payloadBytes, err := json.Marshal(droidSessionNewPayload("claude-opus-5-5", "high", "auto-medium"))
	if err != nil {
		t.Fatal(err)
	}
	var rawResp acpRawSessionResponse
	if err := json.Unmarshal(payloadBytes, &rawResp); err != nil {
		t.Fatal(err)
	}

	// Verify BOTH parseRawConfigOptions and fromSDKConfigOptions produce identical Droid results.
	var sdkResp acp.NewSessionResponse
	if err := json.Unmarshal(payloadBytes, &sdkResp); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name    string
		selects []acpConfigSelect
	}{
		{name: "parseRawConfigOptions", selects: parseRawConfigOptions(rawResp.ConfigOptions)},
		{name: "fromSDKConfigOptions", selects: fromSDKConfigOptions(sdkResp.ConfigOptions)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extracted := extractACPModels(tc.selects, rawResp.Models, droidProfile)
			if extracted.ModelConfigID != "model" {
				t.Fatalf("ModelConfigID = %q, want %q", extracted.ModelConfigID, "model")
			}
			if extracted.ThoughtConfigID != "reasoning_effort" {
				t.Fatalf("ThoughtConfigID = %q, want %q", extracted.ThoughtConfigID, "reasoning_effort")
			}
			if len(extracted.Models) != 5 {
				t.Fatalf("expected 5 models, got %d: %+v", len(extracted.Models), extracted.Models)
			}
			if extracted.Models[0].ID != "claude-opus-5-5" || !extracted.Models[0].Default || extracted.Models[0].ReasoningEffort != "high" {
				t.Fatalf("expected current model claude-opus-5-5 at index 0 with CurrentEffort=high, got %+v", extracted.Models[0])
			}

			byID := make(map[string]protocol.ModelInfo, len(extracted.Models))
			for _, m := range extracted.Models {
				byID[m.ID] = m
			}

			// qwen3.8-max MUST NOT have "-max" stripped!
			qwen, ok := byID["qwen3.8-max"]
			if !ok {
				t.Fatalf("qwen3.8-max was stripped or missing from extracted models: %+v", extracted.Models)
			}
			if qwen.Provider != "Qwen" || qwen.DisplayName != "Qwen 3.8 Max" || !slices.Equal(qwen.Efforts, []string{"low", "medium", "high"}) || qwen.ReasoningEffort != "medium" {
				t.Fatalf("unexpected qwen3.8-max metadata: %+v", qwen)
			}

			// auto has supportedReasoningEfforts:["none"] -> non-reasoning (nil Efforts).
			autoModel := byID["auto"]
			if autoModel.Provider != "Factory" || len(autoModel.Efforts) != 0 || autoModel.ReasoningEffort != "" {
				t.Fatalf("unexpected auto metadata: %+v", autoModel)
			}

			// Non-current model with per-model defaultReasoningEffort="low" preserves its own default.
			ds := byID["deepseek-v4.1-flash"]
			if ds.Provider != "DeepSeek" || !slices.Equal(ds.Efforts, []string{"low", "medium", "high"}) || ds.ReasoningEffort != "low" {
				t.Fatalf("unexpected deepseek-v4.1-flash metadata: %+v", ds)
			}

			// Plain model without _meta.factory falls back to thoughtEfforts despite non-empty legacy models!
			gpt := byID["gpt-5.3-codex"]
			if gpt.Provider != "OpenAI" || !slices.Equal(gpt.Efforts, []string{"low", "medium", "high", "xhigh", "max"}) || gpt.ReasoningEffort != "high" {
				t.Fatalf("expected gpt-5.3-codex to fall back to thoughtEfforts, got %+v", gpt)
			}
		})
	}

	t.Run("legacy_only_preserves_qwen38_max_and_parses_meta", func(t *testing.T) {
		qwenMeta, _ := acp.NewMeta(map[string]any{
			"factory": map[string]any{
				"supportedReasoningEfforts": []string{"low", "medium", "high"},
				"defaultReasoningEffort":    "medium",
			},
		})
		autoMeta, _ := acp.NewMeta(map[string]any{
			"factory": map[string]any{
				"supportedReasoningEfforts": []string{"none"},
				"defaultReasoningEffort":    "none",
			},
		})
		extracted := extractACPModels(nil, &acpLegacyModels{
			CurrentModelId: "qwen3.8-max",
			AvailableModels: []acpLegacyModel{
				{ModelId: "auto", Name: "Auto", Meta: autoMeta},
				{ModelId: "qwen3.8-max", Name: "Qwen 3.8 Max", Meta: qwenMeta},
			},
		}, droidProfile)
		if len(extracted.Models) != 2 {
			t.Fatalf("expected 2 models, got %+v", extracted.Models)
		}
		if extracted.Models[0].ID != "qwen3.8-max" || !extracted.Models[0].Default || !slices.Equal(extracted.Models[0].Efforts, []string{"low", "medium", "high"}) || extracted.Models[0].ReasoningEffort != "medium" {
			t.Fatalf("unexpected legacy qwen3.8-max model[0]: %+v", extracted.Models[0])
		}
		if extracted.Models[1].ID != "auto" || len(extracted.Models[1].Efforts) != 0 {
			t.Fatalf("unexpected legacy auto model[1]: %+v", extracted.Models[1])
		}
	})
}

func TestDroidAutonomyAccessModeSyncAndTransitions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Part 1: Verify initial AccessMode sync when Droid session/new defaults to "auto-medium".
	for _, tc := range []struct {
		name         string
		reqMode      protocol.AccessMode
		wantAutonomy string
		wantAccess   protocol.AccessMode
	}{
		{name: "default_empty_maps_to_normal", reqMode: "", wantAutonomy: "normal", wantAccess: protocol.AccessAsk},
		{name: "ask_maps_to_normal", reqMode: protocol.AccessAsk, wantAutonomy: "normal", wantAccess: protocol.AccessAsk},
		{name: "auto_edit_maps_to_auto_low", reqMode: protocol.AccessAutoEdit, wantAutonomy: "auto-low", wantAccess: protocol.AccessAutoEdit},
		{name: "full_auto_maps_to_auto_high", reqMode: protocol.AccessFullAuto, wantAutonomy: "auto-high", wantAccess: protocol.AccessFullAuto},
		{name: "plan_maps_to_spec", reqMode: protocol.AccessPlan, wantAutonomy: "spec", wantAccess: protocol.AccessPlan},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var (
				mu           sync.Mutex
				currAutonomy = "auto-medium"
				configCalls  []struct{ ConfigID, Value string }
			)
			d := NewDroidDriver("").(*Driver)
			d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
				return newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
					switch req.Method {
					case "initialize":
						send(map[string]any{
							"jsonrpc": "2.0",
							"id":      req.ID,
							"result": map[string]any{
								"protocolVersion": 1,
								"agentCapabilities": map[string]any{
									"sessionCapabilities": map[string]any{"close": map[string]any{}},
								},
							},
						})
					case "session/new":
						mu.Lock()
						payload := droidSessionNewPayload("claude-opus-5-5", "high", currAutonomy)
						mu.Unlock()
						send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": payload})
					case "session/set_config_option":
						var p struct {
							ConfigID string `json:"configId"`
							Value    string `json:"value"`
						}
						_ = json.Unmarshal(req.Params, &p)
						mu.Lock()
						configCalls = append(configCalls, struct{ ConfigID, Value string }{p.ConfigID, p.Value})
						if p.ConfigID == "autonomy_level" {
							currAutonomy = p.Value
						}
						payload := droidSessionNewPayload("claude-opus-5-5", "high", currAutonomy)
						mu.Unlock()
						send(map[string]any{
							"jsonrpc": "2.0",
							"id":      req.ID,
							"result":  map[string]any{"configOptions": payload["configOptions"]},
						})
					case "session/close":
						send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
					}
				}), nil
			}

			handle, err := d.StartSession(ctx, adapter.SessionConfig{
				SessionID:    "sess-droid-init-" + tc.name,
				WorktreePath: t.TempDir(),
				AccessMode:   tc.reqMode,
			})
			if err != nil {
				t.Fatalf("StartSession failed: %v", err)
			}
			defer func() { _ = handle.Close() }()

			mu.Lock()
			gotCalls := slices.Clone(configCalls)
			gotAutonomy := currAutonomy
			mu.Unlock()
			if len(gotCalls) != 1 || gotCalls[0].ConfigID != "autonomy_level" || gotCalls[0].Value != tc.wantAutonomy {
				t.Fatalf("expected initial autonomy_level=%q call, got %+v", tc.wantAutonomy, gotCalls)
			}
			if gotAutonomy != tc.wantAutonomy {
				t.Fatalf("upstream autonomy = %q, want %q", gotAutonomy, tc.wantAutonomy)
			}
			sh := handle.(*sessionHandle)
			sh.mu.Lock()
			gotAccess := sh.accessMode
			sh.mu.Unlock()
			if gotAccess != tc.wantAccess {
				t.Fatalf("session accessMode = %q, want %q", gotAccess, tc.wantAccess)
			}
		})
	}

	// Part 2: Runtime SetAccessMode transitions & upstream CurrentModeUpdate mapping.
	t.Run("runtime_transitions_and_upstream_current_mode_updates", func(t *testing.T) {
		var (
			mu           sync.Mutex
			currAutonomy = "auto-medium"
			configCalls  []struct{ ConfigID, Value string }
			rawTransport *rawACPPipeTransport
		)
		sink := newRecordingSink()
		d := NewDroidDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			rawTransport = newRawACPPipeTransport(func(req rawRPCRequest, send func(any)) {
				switch req.Method {
				case "initialize":
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result": map[string]any{
							"protocolVersion": 1,
							"agentCapabilities": map[string]any{
								"sessionCapabilities": map[string]any{"close": map[string]any{}},
							},
						},
					})
				case "session/new":
					mu.Lock()
					payload := droidSessionNewPayload("claude-opus-5-5", "high", currAutonomy)
					mu.Unlock()
					send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": payload})
				case "session/set_config_option":
					var p struct {
						ConfigID string `json:"configId"`
						Value    string `json:"value"`
					}
					_ = json.Unmarshal(req.Params, &p)
					mu.Lock()
					configCalls = append(configCalls, struct{ ConfigID, Value string }{p.ConfigID, p.Value})
					if p.ConfigID == "autonomy_level" {
						currAutonomy = p.Value
					}
					payload := droidSessionNewPayload("claude-opus-5-5", "high", currAutonomy)
					mu.Unlock()
					send(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"result":  map[string]any{"configOptions": payload["configOptions"]},
					})
				case "session/close":
					send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
				}
			})
			return rawTransport, nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-droid-runtime",
			WorktreePath: t.TempDir(),
			AccessMode:   protocol.AccessAsk,
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		transitions := []struct {
			target       protocol.AccessMode
			wantAutonomy string
		}{
			{protocol.AccessAutoEdit, "auto-low"},
			{protocol.AccessFullAuto, "auto-high"},
			{protocol.AccessPlan, "spec"},
			{protocol.AccessAsk, "normal"},
		}
		for _, tr := range transitions {
			if err := handle.SetAccessMode(ctx, tr.target); err != nil {
				t.Fatalf("SetAccessMode(%s) failed: %v", tr.target, err)
			}
			mu.Lock()
			gotAutonomy := currAutonomy
			mu.Unlock()
			if gotAutonomy != tr.wantAutonomy {
				t.Fatalf("after SetAccessMode(%s), upstream autonomy = %q, want %q", tr.target, gotAutonomy, tr.wantAutonomy)
			}
		}

		// Upstream CurrentModeUpdate notifications map Droid autonomy modes to canonical AccessMode.
		for _, up := range []struct {
			modeID     string
			wantAccess protocol.AccessMode
		}{
			{"spec", protocol.AccessPlan},
			{"auto-low", protocol.AccessAutoEdit},
			{"auto-medium", protocol.AccessFullAuto},
			{"normal", protocol.AccessAsk},
		} {
			sink.reset()
			rawTransport.sendNotification("session/update", map[string]any{
				"sessionId": "ses_droid_1",
				"update": map[string]any{
					"sessionUpdate": "current_mode_update",
					"currentModeId": up.modeID,
				},
			})
			sink.waitFor(t, 3*time.Second, func(evs []recordedEvent) bool {
				for _, e := range evs {
					if e.typ == protocol.EventSessionUpdated {
						if sess, ok := e.payload.(protocol.Session); ok && sess.AccessMode == up.wantAccess {
							return true
						}
					}
				}
				return false
			})
		}
	})
}

func TestDroidPromptWhileRunningSteersMidTurn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	worktree := t.TempDir()
	turn1Entered := make(chan struct{})
	turn1Release := make(chan struct{})
	steerReceived := make(chan string, 1)

	agent := newMockACPAgent()
	meta, err := acp.NewMeta(map[string]any{
		"terminal-auth": true,
		"factory": map[string]any{
			"modelsList":         true,
			"promptWhileRunning": true,
			"messageRetraction":  true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	agent.agentCapsMeta = meta

	var promptCalls atomic.Int32
	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		n := promptCalls.Add(1)
		if n == 1 {
			_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update:    acp.UpdateAgentMessageText("Droid working on turn 1..."),
			})
			close(turn1Entered)
			<-turn1Release
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}
		var text string
		for _, b := range params.Prompt {
			if b.Text != nil {
				text += b.Text.Text
			}
		}
		steerReceived <- text
		_ = a.conn.SessionUpdate(pCtx, acp.SessionNotification{
			SessionId: params.SessionId,
			Update:    acp.UpdateAgentMessageText("Droid applied steer: " + text),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	sink := newRecordingSink()
	d := NewDroidDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-droid-steer",
		WorktreePath: worktree,
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	defer func() { _ = handle.Close() }()

	if !handle.Capabilities().CanSteer {
		t.Fatalf("expected Droid ACP CanSteer=true via agentCapabilities._meta.factory.promptWhileRunning, got %+v", handle.Capabilities())
	}

	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-droid-1", Prompt: "Initial Droid task"}); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}
	<-turn1Entered

	if err := handle.SteerTurn(ctx, adapter.SteerRequest{
		TurnID:      "turn-droid-1",
		Instruction: "Also cover edge cases",
	}); err != nil {
		t.Fatalf("SteerTurn: %v", err)
	}

	select {
	case got := <-steerReceived:
		if got != "Also cover edge cases" {
			t.Fatalf("unexpected steered prompt text: %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Droid concurrent session/prompt steer")
	}

	close(turn1Release)

	evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		hasSteered, hasCompleted := false, false
		for _, ev := range evs {
			if ev.typ == protocol.EventTurnSteered {
				hasSteered = true
			}
			if ev.typ == protocol.EventTurnCompleted {
				hasCompleted = true
			}
		}
		return hasSteered && hasCompleted
	})
	completedCount := 0
	for _, ev := range evs {
		if ev.typ == protocol.EventTurnCompleted {
			completedCount++
		}
	}
	if completedCount != 1 {
		t.Fatalf("expected single EventTurnCompleted after Droid steered continuation settles, got %d", completedCount)
	}
}

func TestACPUsageCacheWriteCostDeltaAndActiveModel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t.Run("opencode_cache_write_cost_deltas_and_active_model", func(t *testing.T) {
		worktree := t.TempDir()
		agent := newMockACPAgent()
		var promptCalls atomic.Int32

		agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
			n := promptCalls.Add(1)
			conn := a.peer()
			sid := params.SessionId

			switch n {
			case 1:
				// Two USD cumulative UsageUpdate notifications + one non-USD (ignored).
				_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: sid,
					Update: acp.SessionUpdate{
						UsageUpdate: &acp.SessionUsageUpdate{
							Size: 200000,
							Used: 1200,
							Cost: &acp.Cost{Amount: 0.010, Currency: "USD"},
						},
					},
				})
				_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: sid,
					Update: acp.SessionUpdate{
						UsageUpdate: &acp.SessionUsageUpdate{
							Size: 200000,
							Used: 1730,
							Cost: &acp.Cost{Amount: 99.0, Currency: "EUR"},
						},
					},
				})
				_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: sid,
					Update: acp.SessionUpdate{
						UsageUpdate: &acp.SessionUsageUpdate{
							Size: 200000,
							Used: 1730,
							Cost: &acp.Cost{Amount: 0.025, Currency: "USD"},
						},
					},
				})
				thought1 := int64(50)
				cached1 := int64(300)
				cacheWrite1 := int64(180)
				return acp.PromptResponse{
					StopReason: acp.StopReasonEndTurn,
					Usage: &acp.Usage{
						InputTokens:       1000,
						OutputTokens:      200,
						ThoughtTokens:     &thought1,
						CachedReadTokens:  &cached1,
						CachedWriteTokens: &cacheWrite1,
						TotalTokens:       1730,
					},
				}, nil

			case 2:
				// Cumulative USD cost + cumulative token counts (including CachedWriteTokens).
				_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: sid,
					Update: acp.SessionUpdate{
						UsageUpdate: &acp.SessionUsageUpdate{
							Size: 200000,
							Used: 4470,
							Cost: &acp.Cost{Amount: 0.060, Currency: "usd"},
						},
					},
				})
				thought2 := int64(90)
				cached2 := int64(900)
				cacheWrite2 := int64(430)
				return acp.PromptResponse{
					StopReason: acp.StopReasonEndTurn,
					Usage: &acp.Usage{
						InputTokens:       2500, // +1500
						OutputTokens:      550,  // +350
						ThoughtTokens:     &thought2, // +40
						CachedReadTokens:  &cached2,  // +600
						CachedWriteTokens: &cacheWrite2, // +250
						TotalTokens:       4470,
					},
				}, nil

			case 3:
				// Cost reset (< previous 0.060) and nil PromptResponse.Usage -> allocates TokenUsage for cost.
				_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: sid,
					Update: acp.SessionUpdate{
						UsageUpdate: &acp.SessionUsageUpdate{
							Size: 200000,
							Used: 500,
							Cost: &acp.Cost{Amount: 0.012, Currency: "USD"},
						},
					},
				})
				return acp.PromptResponse{
					StopReason: acp.StopReasonEndTurn,
					Usage:      nil,
				}, nil

			default:
				// Unchanged cumulative cost -> delta 0, nil Usage -> stays nil.
				_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
					SessionId: sid,
					Update: acp.SessionUpdate{
						UsageUpdate: &acp.SessionUsageUpdate{
							Size: 200000,
							Used: 500,
							Cost: &acp.Cost{Amount: 0.012, Currency: "USD"},
						},
					},
				})
				return acp.PromptResponse{
					StopReason: acp.StopReasonEndTurn,
					Usage:      nil,
				}, nil
			}
		}

		sink := newRecordingSink()
		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-acp-usage",
			WorktreePath: worktree,
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		amp, ok := handle.(adapter.ActiveModelProvider)
		if !ok {
			t.Fatal("ACP SessionHandle must implement adapter.ActiveModelProvider")
		}
		if got := amp.ActiveModel(); got != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("initial ActiveModel() = %q, want %q", got, "anthropic/claude-sonnet-4-5")
		}

		waitDone := func(turnID string) protocol.TurnCompletedPayload {
			t.Helper()
			evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
				for _, e := range evs {
					if e.typ == protocol.EventTurnCompleted && e.turnID == turnID {
						return true
					}
				}
				return false
			})
			for _, e := range evs {
				if e.typ == protocol.EventTurnCompleted && e.turnID == turnID {
					return e.payload.(protocol.TurnCompletedPayload)
				}
			}
			t.Fatalf("missing TurnCompleted for %s", turnID)
			return protocol.TurnCompletedPayload{}
		}

		// Turn 1
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "t1", Prompt: "first"}); err != nil {
			t.Fatalf("Turn 1 StartTurn: %v", err)
		}
		done1 := waitDone("t1")
		if done1.Harness != protocol.HarnessOpenCode || done1.Model != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("Turn 1 Harness/Model = (%q, %q)", done1.Harness, done1.Model)
		}
		if done1.Usage == nil ||
			done1.Usage.InputTokens != 1000 ||
			done1.Usage.OutputTokens != 200 ||
			done1.Usage.ReasoningTokens != 50 ||
			done1.Usage.CachedTokens != 300 ||
			done1.Usage.CacheWriteTokens != 180 ||
			math.Abs(done1.Usage.CostUSD-0.025) > 1e-9 ||
			done1.Usage.CostSource != protocol.UsageCostSourceReported {
			t.Fatalf("Turn 1 unexpected usage: %+v", done1.Usage)
		}

		// Switch model before Turn 2
		if err := handle.SetModel(ctx, "openai/gpt-5.3-codex"); err != nil {
			t.Fatalf("SetModel: %v", err)
		}
		if got := amp.ActiveModel(); got != "openai/gpt-5.3-codex" {
			t.Fatalf("post-SetModel ActiveModel() = %q, want %q", got, "openai/gpt-5.3-codex")
		}

		// Turn 2
		sink.reset()
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "t2", Prompt: "second"}); err != nil {
			t.Fatalf("Turn 2 StartTurn: %v", err)
		}
		done2 := waitDone("t2")
		if done2.Harness != protocol.HarnessOpenCode || done2.Model != "openai/gpt-5.3-codex" {
			t.Fatalf("Turn 2 Harness/Model = (%q, %q)", done2.Harness, done2.Model)
		}
		if done2.Usage == nil ||
			done2.Usage.InputTokens != 1500 ||
			done2.Usage.OutputTokens != 350 ||
			done2.Usage.ReasoningTokens != 40 ||
			done2.Usage.CachedTokens != 600 ||
			done2.Usage.CacheWriteTokens != 250 ||
			math.Abs(done2.Usage.CostUSD-0.035) > 1e-9 ||
			done2.Usage.CostSource != protocol.UsageCostSourceReported {
			t.Fatalf("Turn 2 unexpected usage delta: %+v", done2.Usage)
		}

		// Turn 3: reset cost baseline + nil resp.Usage -> cost attached on newly allocated TokenUsage.
		sink.reset()
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "t3", Prompt: "third"}); err != nil {
			t.Fatalf("Turn 3 StartTurn: %v", err)
		}
		done3 := waitDone("t3")
		if done3.Usage == nil ||
			done3.Usage.InputTokens != 0 ||
			done3.Usage.OutputTokens != 0 ||
			done3.Usage.CacheWriteTokens != 0 ||
			math.Abs(done3.Usage.CostUSD-0.012) > 1e-9 ||
			done3.Usage.CostSource != protocol.UsageCostSourceReported {
			t.Fatalf("Turn 3 unexpected cost-only usage after reset: %+v", done3.Usage)
		}

		// Turn 4: unchanged cumulative cost -> delta is 0 and TurnCompleted.Usage stays nil.
		sink.reset()
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "t4", Prompt: "fourth"}); err != nil {
			t.Fatalf("Turn 4 StartTurn: %v", err)
		}
		done4 := waitDone("t4")
		if done4.Usage != nil {
			t.Fatalf("Turn 4 expected nil Usage when no new tokens or cost delta, got %+v", done4.Usage)
		}
	})

	t.Run("antigravity_harness_and_model_on_turn_completed", func(t *testing.T) {
		agent := newMockACPAgent()
		agent.promptHandler = func(_ context.Context, _ *mockACPAgent, _ acp.PromptRequest) (acp.PromptResponse, error) {
			cw := int64(75)
			return acp.PromptResponse{
				StopReason: acp.StopReasonEndTurn,
				Usage: &acp.Usage{
					InputTokens:       300,
					OutputTokens:      90,
					CachedWriteTokens: &cw,
					TotalTokens:       465,
				},
			}, nil
		}

		sink := newRecordingSink()
		d := NewAntigravityDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-agy-usage",
			WorktreePath: t.TempDir(),
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession: %v", err)
		}
		defer func() { _ = handle.Close() }()

		if got := handle.(adapter.ActiveModelProvider).ActiveModel(); got != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("Antigravity ActiveModel() = %q", got)
		}
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "agy-t1", Prompt: "hello"}); err != nil {
			t.Fatalf("StartTurn: %v", err)
		}
		evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, e := range evs {
				if e.typ == protocol.EventTurnCompleted && e.turnID == "agy-t1" {
					return true
				}
			}
			return false
		})
		var done *protocol.TurnCompletedPayload
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "agy-t1" {
				p := e.payload.(protocol.TurnCompletedPayload)
				done = &p
			}
		}
		if done == nil || done.Harness != protocol.HarnessAntigravity || done.Model != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("unexpected Antigravity TurnCompletedPayload: %+v", done)
		}
		if done.Usage == nil || done.Usage.CacheWriteTokens != 75 || done.Usage.CostUSD != 0 || done.Usage.CostSource != "" {
			t.Fatalf("unexpected Antigravity Usage: %+v", done.Usage)
		}
	})

	t.Run("droid_harness_and_model_on_turn_completed", func(t *testing.T) {
		agent := newMockACPAgent()
		agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
			_ = a.peer().SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: params.SessionId,
				Update: acp.SessionUpdate{
					UsageUpdate: &acp.SessionUsageUpdate{
						Size: 200000,
						Used: 840,
						Cost: &acp.Cost{Amount: 0.018, Currency: "USD"},
					},
				},
			})
			cw := int64(110)
			cached := int64(230)
			return acp.PromptResponse{
				StopReason: acp.StopReasonEndTurn,
				Usage: &acp.Usage{
					InputTokens:       400,
					OutputTokens:      100,
					CachedReadTokens:  &cached,
					CachedWriteTokens: &cw,
					TotalTokens:       840,
				},
			}, nil
		}

		sink := newRecordingSink()
		d := NewDroidDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			return newPipeTransport(agent), nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-droid-usage",
			WorktreePath: t.TempDir(),
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession: %v", err)
		}
		defer func() { _ = handle.Close() }()

		if got := handle.(adapter.ActiveModelProvider).ActiveModel(); got != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("Droid ActiveModel() = %q", got)
		}
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "droid-t1", Prompt: "hello droid"}); err != nil {
			t.Fatalf("StartTurn: %v", err)
		}
		evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, e := range evs {
				if e.typ == protocol.EventTurnCompleted && e.turnID == "droid-t1" {
					return true
				}
			}
			return false
		})
		var done *protocol.TurnCompletedPayload
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "droid-t1" {
				p := e.payload.(protocol.TurnCompletedPayload)
				done = &p
			}
		}
		if done == nil || done.Harness != protocol.HarnessDroid || done.Model != "anthropic/claude-sonnet-4-5" {
			t.Fatalf("unexpected Droid TurnCompletedPayload: %+v", done)
		}
		if done.Usage == nil ||
			done.Usage.InputTokens != 400 ||
			done.Usage.OutputTokens != 100 ||
			done.Usage.CachedTokens != 230 ||
			done.Usage.CacheWriteTokens != 110 ||
			math.Abs(done.Usage.CostUSD-0.018) > 1e-9 ||
			done.Usage.CostSource != protocol.UsageCostSourceReported {
			t.Fatalf("unexpected Droid Usage: %+v", done.Usage)
		}
	})
}

func TestResolveAttachmentText_SkipsFilesystemForNonFileKinds(t *testing.T) {
	dir := t.TempDir()
	secretPath := filepath.Join(dir, "sess_target.txt")
	if err := os.WriteFile(secretPath, []byte("TOP_SECRET_DISK_CONTENT"), 0o600); err != nil {
		t.Fatalf("write fixture file: %v", err)
	}

	// File and range attachments with empty Content still read from disk.
	if got := resolveAttachmentText(dir, protocol.ContextAttachment{
		Kind: protocol.ContextAttachmentFile,
		Path: "sess_target.txt",
	}); got != "TOP_SECRET_DISK_CONTENT" {
		t.Fatalf("expected file attachment to read disk content, got %q", got)
	}

	// Non-file attachments (session, peer_awareness, handoff, diff_annotation) with empty Content
	// MUST NOT probe the filesystem even when Path matches an existing file in cwd.
	for _, kind := range []string{
		protocol.ContextAttachmentSession,
		"peer_awareness",
		protocol.ContextAttachmentHandoff,
		protocol.ContextAttachmentDiffAnnotation,
	} {
		got := resolveAttachmentText(dir, protocol.ContextAttachment{
			Kind: kind,
			Path: "sess_target.txt",
		})
		if got != "" {
			t.Fatalf("expected empty text for kind=%q without Content, got %q", kind, got)
		}
	}

	// Hydrated session attachment with explicit Content passes through cleanly.
	xml := `<skein_mentioned_session id="s-2" title="Sibling">ok</skein_mentioned_session>`
	if got := resolveAttachmentText(dir, protocol.ContextAttachment{
		Kind:    protocol.ContextAttachmentSession,
		Path:    "sess_target.txt",
		Content: xml,
	}); got != xml {
		t.Fatalf("expected explicit session Content preserved, got %q", got)
	}
}

func TestResolveAttachmentTextAndPromptBlocks_OfficeBinaryAndDataURIGuards(t *testing.T) {
	dir := t.TempDir()

	// 1. Binary .xlsx (PK\x03\x04 + NUL bytes) on disk -> empty embedded text, ResourceLinkBlock emitted.
	xlsxPath := filepath.Join(dir, "budget.xlsx")
	xlsxBytes := append([]byte{'P', 'K', 0x03, 0x04, 0x14, 0x00, 0x06, 0x00}, []byte("[Content_Types].xml\x00\x00\x01\x02")...)
	if err := os.WriteFile(xlsxPath, xlsxBytes, 0o600); err != nil {
		t.Fatalf("write xlsx fixture: %v", err)
	}
	xlsxAtt := protocol.ContextAttachment{
		Kind: protocol.ContextAttachmentFile,
		Path: "budget.xlsx",
	}
	if got := resolveAttachmentText(dir, xlsxAtt); got != "" {
		t.Fatalf("expected empty resolveAttachmentText for binary .xlsx, got %d bytes", len(got))
	}

	caps := acp.PromptCapabilities{Image: true, EmbeddedContext: true}
	xlsxBlocks := buildPromptBlocks(dir, caps, adapter.TurnRequest{
		Prompt:      "inspect budget",
		Attachments: []protocol.ContextAttachment{xlsxAtt},
	})
	if len(xlsxBlocks) != 2 {
		t.Fatalf("expected 2 prompt blocks for .xlsx + prompt, got %d", len(xlsxBlocks))
	}
	if xlsxBlocks[0].ResourceLink == nil || xlsxBlocks[0].Resource != nil {
		t.Fatalf("expected ResourceLinkBlock (and nil Resource) for binary .xlsx, got %+v", xlsxBlocks[0])
	}
	if xlsxBlocks[0].ResourceLink.Name != "budget.xlsx" || !strings.HasSuffix(xlsxBlocks[0].ResourceLink.Uri, "/budget.xlsx") {
		t.Fatalf("unexpected ResourceLinkBlock metadata for .xlsx: %+v", xlsxBlocks[0].ResourceLink)
	}

	// 2. Binary .pdf (%PDF- header without NUL bytes) on disk -> empty embedded text, ResourceLinkBlock emitted.
	pdfPath := filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog >>\nendobj\n"), 0o600); err != nil {
		t.Fatalf("write pdf fixture: %v", err)
	}
	pdfAtt := protocol.ContextAttachment{Kind: protocol.ContextAttachmentFile, Path: "report.pdf"}
	if got := resolveAttachmentText(dir, pdfAtt); got != "" {
		t.Fatalf("expected empty resolveAttachmentText for .pdf, got %q", got)
	}
	pdfBlocks := buildPromptBlocks(dir, caps, adapter.TurnRequest{
		Prompt:      "summarize report",
		Attachments: []protocol.ContextAttachment{pdfAtt},
	})
	if pdfBlocks[0].ResourceLink == nil || pdfBlocks[0].Resource != nil {
		t.Fatalf("expected ResourceLinkBlock for .pdf, got %+v", pdfBlocks[0])
	}

	// 3. Non-image data:application/pdf;base64,... inline content -> never dumped as raw base64.
	pdfDataURI := "data:application/pdf;base64," + base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 fake payload"))
	inlinePDFWithPath := protocol.ContextAttachment{
		Kind:    protocol.ContextAttachmentFile,
		Path:    "uploaded.pdf",
		Content: pdfDataURI,
	}
	if got := resolveAttachmentText(dir, inlinePDFWithPath); got != "" {
		t.Fatalf("expected empty text for inline non-image data URI, got %q", got)
	}
	inlineBlocks := buildPromptBlocks(dir, caps, adapter.TurnRequest{
		Prompt:      "check pdf",
		Attachments: []protocol.ContextAttachment{inlinePDFWithPath},
	})
	if inlineBlocks[0].ResourceLink == nil || inlineBlocks[0].Resource != nil {
		t.Fatalf("expected ResourceLinkBlock for non-image base64 data URI, got %+v", inlineBlocks[0])
	}
	// Even with EmbeddedContext=false (fallback XML), raw base64 MUST NOT appear.
	fallbackBlocks := buildPromptBlocks(dir, acp.PromptCapabilities{Image: false, EmbeddedContext: false}, adapter.TurnRequest{
		Prompt:      "check pdf",
		Attachments: []protocol.ContextAttachment{inlinePDFWithPath},
	})
	if fallbackBlocks[0].Text == nil || strings.Contains(fallbackBlocks[0].Text.Text, ";base64,") || strings.Contains(fallbackBlocks[0].Text.Text, "JVBERi0") {
		t.Fatalf("fallback XML leaked raw base64 data URI: %+v", fallbackBlocks[0].Text)
	}

	// 4. Oversized inline text (>256 KiB) truncates at a valid UTF-8 boundary with "\n...[truncated]".
	prefix := strings.Repeat("a", maxEmbeddedAttachmentTextBytes-1)
	oversizedInline := prefix + "中" + strings.Repeat("b", 100)
	truncated := resolveAttachmentText(dir, protocol.ContextAttachment{
		Kind:    protocol.ContextAttachmentFile,
		Path:    "notes.md",
		Content: oversizedInline,
	})
	if !strings.HasSuffix(truncated, "\n...[truncated]") {
		t.Fatalf("expected truncation suffix, got tail %q", truncated[max(0, len(truncated)-32):])
	}
	if !utf8.ValidString(truncated) {
		t.Fatal("truncated inline attachment split a UTF-8 rune")
	}
	if !strings.HasPrefix(truncated, prefix+"\n...[truncated]") {
		t.Fatalf("expected UTF-8 safe cut right before multi-byte rune, got len=%d", len(truncated))
	}

	// 5. Oversized disk text (>256 KiB) emits ResourceLinkBlock when unsliced, but allows <=2 MiB slicing.
	bigCSVLines := make([]string, 0, 12000)
	bigCSVLines = append(bigCSVLines, "id,name,amount")
	bigCSVLines = append(bigCSVLines, "1,alpha,100")
	bigCSVLines = append(bigCSVLines, "2,beta,200")
	for i := 3; i < 12000; i++ {
		bigCSVLines = append(bigCSVLines, fmt.Sprintf("%d,item-%05d,999.99,extra-padding-columns-here", i, i))
	}
	bigCSVPath := filepath.Join(dir, "ledger.csv")
	if err := os.WriteFile(bigCSVPath, []byte(strings.Join(bigCSVLines, "\n")), 0o600); err != nil {
		t.Fatalf("write big csv: %v", err)
	}
	if got := resolveAttachmentText(dir, protocol.ContextAttachment{Kind: protocol.ContextAttachmentFile, Path: "ledger.csv"}); got != "" {
		t.Fatalf("expected empty embedded text for >256 KiB unsliced file, got %d bytes", len(got))
	}
	bigBlocks := buildPromptBlocks(dir, caps, adapter.TurnRequest{
		Prompt:      "analyze ledger",
		Attachments: []protocol.ContextAttachment{{Kind: protocol.ContextAttachmentFile, Path: "ledger.csv"}},
	})
	if bigBlocks[0].ResourceLink == nil || bigBlocks[0].Resource != nil {
		t.Fatalf("expected ResourceLinkBlock for >256 KiB unsliced file, got %+v", bigBlocks[0])
	}
	sliced := resolveAttachmentText(dir, protocol.ContextAttachment{
		Kind:      protocol.ContextAttachmentRange,
		Path:      "ledger.csv",
		StartLine: 2,
		EndLine:   3,
	})
	if sliced != "1,alpha,100\n2,beta,200" {
		t.Fatalf("expected clean slice for >256 KiB file with StartLine/EndLine, got %q", sliced)
	}

	// 6. Normal text .go / .md / .csv files still embed cleanly as ResourceBlock.
	fixtures := map[string]string{
		"main.go":   "package main\nfunc main() {}\n",
		"README.md": "# Title\n\nSome markdown notes.\n",
		"small.csv": "col1,col2\n10,20\n",
	}
	for name, body := range fixtures {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		att := protocol.ContextAttachment{Kind: protocol.ContextAttachmentFile, Path: name}
		if got := resolveAttachmentText(dir, att); got != body {
			t.Fatalf("expected %s text preserved, got %q", name, got)
		}
		blocks := buildPromptBlocks(dir, caps, adapter.TurnRequest{
			Prompt:      "read " + name,
			Attachments: []protocol.ContextAttachment{att},
		})
		if blocks[0].Resource == nil || blocks[0].Resource.Resource.TextResourceContents == nil {
			t.Fatalf("expected embedded TextResourceContents for %s, got %+v", name, blocks[0])
		}
		if blocks[0].Resource.Resource.TextResourceContents.Text != body {
			t.Fatalf("embedded text mismatch for %s: got %q, want %q", name, blocks[0].Resource.Resource.TextResourceContents.Text, body)
		}
	}

	// 7. Directory attachments never attempt to read directory bytes and emit a ResourceLinkBlock preserving trailing '/'.
	subDir := filepath.Join(dir, "apps", "gui")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", subDir, err)
	}
	dirAtt := protocol.ContextAttachment{Kind: protocol.ContextAttachmentFile, Path: "apps/gui/"}
	if got := resolveAttachmentText(dir, dirAtt); got != "" {
		t.Fatalf("expected empty resolveAttachmentText for directory attachment, got %q", got)
	}
	dirBlocks := buildPromptBlocks(dir, caps, adapter.TurnRequest{
		Prompt:      "inspect @apps/gui/",
		Attachments: []protocol.ContextAttachment{dirAtt},
	})
	if len(dirBlocks) != 2 || dirBlocks[0].ResourceLink == nil || dirBlocks[0].Resource != nil {
		t.Fatalf("expected ResourceLinkBlock for directory attachment, got %+v", dirBlocks)
	}
	if dirBlocks[0].ResourceLink.Name != "gui/" {
		t.Fatalf("expected ResourceLink.Name = %q, got %q", "gui/", dirBlocks[0].ResourceLink.Name)
	}
}

func TestACPIdleDisconnectTransitionsToStoppedWithoutError(t *testing.T) {
	t.Run("idle_exit_emits_stopped_without_error", func(t *testing.T) {
		ctx := context.Background()
		agent := newMockACPAgent()
		sink := newRecordingSink()

		var pt *pipeTransport
		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			pt = newPipeTransport(agent)
			return pt, nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-acp-idle-exit",
			WorktreePath: t.TempDir(),
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		sink.reset()

		// Simulate an unexpected idle subprocess exit (EOF on agent stdout without calling handle.Close()).
		_ = pt.agentStdoutW.Close()
		_ = pt.clientStdinW.Close()

		evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.typ == protocol.EventSessionUpdated {
					if snap, ok := ev.payload.(protocol.Session); ok && snap.Status == protocol.SessionStopped {
						return true
					}
				}
			}
			return false
		})

		var stoppedSnap *protocol.Session
		for _, ev := range evs {
			if ev.typ == protocol.EventSessionError {
				t.Fatalf("idle ACP subprocess exit must NOT emit EventSessionError, got: %+v", ev.payload)
			}
			if ev.typ == protocol.EventSessionUpdated {
				if snap, ok := ev.payload.(protocol.Session); ok && snap.Status == protocol.SessionStopped {
					cp := snap
					stoppedSnap = &cp
				}
			}
		}
		if stoppedSnap == nil {
			t.Fatal("expected EventSessionUpdated with Status == SessionStopped")
		}
		if stoppedSnap.ID != "sess-acp-idle-exit" || stoppedSnap.Harness != protocol.HarnessOpenCode {
			t.Fatalf("unexpected stopped session snapshot: %+v", *stoppedSnap)
		}

		// Subsequent StartTurn on the dead handle must fail cleanly instead of hanging.
		turnErr := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "after-idle-exit", Prompt: "hi"})
		var rpcErr *protocol.RPCError
		if !errors.As(turnErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrHarnessUnavailable {
			t.Fatalf("expected ErrHarnessUnavailable after idle exit, got %v", turnErr)
		}
	})

	t.Run("active_turn_disconnect_still_emits_session_error", func(t *testing.T) {
		ctx := context.Background()
		agent := newMockACPAgent()
		sink := newRecordingSink()

		turnStarted := make(chan struct{})
		agent.promptHandler = func(pCtx context.Context, _ *mockACPAgent, _ acp.PromptRequest) (acp.PromptResponse, error) {
			close(turnStarted)
			<-pCtx.Done()
			return acp.PromptResponse{}, pCtx.Err()
		}

		var pt *pipeTransport
		d := NewOpenCodeDriver("").(*Driver)
		d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
			pt = newPipeTransport(agent)
			return pt, nil
		}

		handle, err := d.StartSession(ctx, adapter.SessionConfig{
			SessionID:    "sess-acp-active-crash",
			WorktreePath: t.TempDir(),
			Sink:         sink,
		})
		if err != nil {
			t.Fatalf("StartSession failed: %v", err)
		}
		defer func() { _ = handle.Close() }()

		sink.reset()
		if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-crash", Prompt: "work"}); err != nil {
			t.Fatalf("StartTurn failed: %v", err)
		}

		select {
		case <-turnStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for promptHandler to start")
		}

		// Kill the transport mid-turn.
		_ = pt.agentStdoutW.Close()
		_ = pt.clientStdinW.Close()

		evs := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
			for _, ev := range evs {
				if ev.typ == protocol.EventSessionError {
					return true
				}
			}
			return false
		})

		var errPayload *protocol.SessionErrorPayload
		for _, ev := range evs {
			if ev.typ == protocol.EventSessionError {
				p := ev.payload.(protocol.SessionErrorPayload)
				errPayload = &p
			}
		}
		if errPayload == nil {
			t.Fatal("expected EventSessionError on mid-turn ACP disconnect")
		}
		if errPayload.Recoverable {
			t.Fatalf("expected Recoverable == false on mid-turn disconnect, got %+v", *errPayload)
		}
	})
}

func TestACPMapWorkLogKindAndCollabInputBounds(t *testing.T) {
	cases := []struct {
		kind acp.ToolKind
		name string
		want string
	}{
		{acp.ToolKindOther, "invoke_subagent", "subagent"},
		{"", "default_api:invoke_subagent", "subagent"},
		{acp.ToolKindOther, "spawn_agent", "subagent"},
		{acp.ToolKindOther, "task", "subagent"},
		{acp.ToolKindOther, "agent", "subagent"},
		{acp.ToolKindOther, "send_message", "tool"},
		{acp.ToolKindOther, "define_subagent", "tool"},
		{acp.ToolKindOther, "manage_subagents", "tool"},
		{acp.ToolKindOther, "manage_task", "tool"},
		{acp.ToolKindOther, "update_steps", "tool"},
		{acp.ToolKindOther, "wait", "tool"},
		{acp.ToolKindOther, "ask_question", "tool"},
		{acp.ToolKindOther, "search_web", "tool"},
		{"", "update_steps", "tool"},
		{acp.ToolKindExecute, "bash", "command"},
		{acp.ToolKindExecute, "run_command", "command"},
		{acp.ToolKindOther, "run_command", "command"},
		{acp.ToolKindRead, "read_file", "read"},
		{acp.ToolKindEdit, "edit_file", "edit"},
		{acp.ToolKindSearch, "grep", "search"},
	}
	for _, tc := range cases {
		if got := mapWorkLogKind(tc.kind, tc.name); got != tc.want {
			t.Errorf("mapWorkLogKind(%q, %q) = %q, want %q", tc.kind, tc.name, got, tc.want)
		}
	}

	// Verify bridge ToolCall uses BoundToolInputJSONFor (24 KiB budget for invoke_subagent)
	// and emits canonical WorkLog kinds for invoke_subagent ("subagent") and send_message ("tool").
	sink := newRecordingSink()
	sh := &sessionHandle{
		cfg: adapter.SessionConfig{
			SessionID: "sess-acp-collab-bridge",
			Sink:      sink,
		},
		tools: make(map[string]*trackedToolCall),
		diffs: newDiffTracker(t.TempDir()),
	}
	bridge := &acpClientBridge{session: sh}

	brief14K := strings.Repeat("Architecture brief paragraph for colleague.\n", 320) // ~14 KiB > 8 KiB standard cap
	subInput, err := json.Marshal(map[string]any{
		"TypeName":  "self",
		"Role":      "Core Engineer",
		"Model":     "inherit",
		"Workspace": "branch",
		"Prompt":    brief14K,
	})
	if err != nil {
		t.Fatal(err)
	}
	invokeName := "invoke_subagent"
	if err := bridge.SessionUpdate(context.Background(), acp.SessionNotification{
		SessionId: "ses_1",
		Update: acp.SessionUpdate{
			ToolCall: &acp.SessionUpdateToolCall{
				SessionUpdate: "tool_call",
				ToolCallId:    "call-sub-1",
				Title:         "Run invoke_subagent",
				Name:          &invokeName,
				Kind:          acp.ToolKindOther,
				Status:        acp.ToolCallStatusInProgress,
				RawInput:      subInput,
			},
		},
	}); err != nil {
		t.Fatalf("SessionUpdate(invoke_subagent): %v", err)
	}

	msgName := "send_message"
	if err := bridge.SessionUpdate(context.Background(), acp.SessionNotification{
		SessionId: "ses_1",
		Update: acp.SessionUpdate{
			ToolCall: &acp.SessionUpdateToolCall{
				SessionUpdate: "tool_call",
				ToolCallId:    "call-msg-1",
				Title:         "Run send_message",
				Name:          &msgName,
				Kind:          acp.ToolKindOther,
				Status:        acp.ToolCallStatusCompleted,
				RawInput:      json.RawMessage(`{"Recipient":"conv-1","Message":"Sync tokens."}`),
			},
		},
	}); err != nil {
		t.Fatalf("SessionUpdate(send_message): %v", err)
	}

	evs := sink.snapshot()
	var subTC *protocol.ToolCallPayload
	var subWL, msgWL *protocol.WorkLogPayload
	for _, ev := range evs {
		switch ev.typ {
		case protocol.EventToolCallStarted:
			p := ev.payload.(protocol.ToolCallPayload)
			if p.ToolCallID == "call-sub-1" {
				cp := p
				subTC = &cp
			}
		case protocol.EventWorkLogEntry:
			p := ev.payload.(protocol.WorkLogPayload)
			if p.EntryID == "call-sub-1" {
				cp := p
				subWL = &cp
			}
			if p.EntryID == "call-msg-1" {
				cp := p
				msgWL = &cp
			}
		}
	}
	if subTC == nil || string(subTC.Input) != string(subInput) {
		t.Fatalf("expected 14 KiB invoke_subagent input preserved verbatim (got len=%d want len=%d)",
			len(subTC.Input), len(subInput))
	}
	if subWL == nil || subWL.Kind != "subagent" {
		t.Fatalf("expected invoke_subagent WorkLog Kind='subagent', got %+v", subWL)
	}
	if msgWL == nil || msgWL.Kind != "tool" {
		t.Fatalf("expected send_message WorkLog Kind='tool', got %+v", msgWL)
	}
}

func TestNormalizeACPPath(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "whitespace", in: "   \t\n ", want: ""},
		{name: "leading_slash_drive_upper", in: "/C:/Users/repo/a.go", want: "C:/Users/repo/a.go"},
		{name: "leading_slash_drive_lower_backslash", in: `/c:\Users\repo\a.go`, want: `c:\Users\repo\a.go`},
		{name: "leading_backslash_drive", in: `\C:\Users\repo\a.go`, want: `C:\Users\repo\a.go`},
		{name: "trimmed_leading_slash_drive", in: "  /C:/Users/repo/a.go  ", want: "C:/Users/repo/a.go"},
		{name: "file_uri_windows", in: "file:///C:/Users/repo/a.go", want: "C:/Users/repo/a.go"},
		{name: "file_uri_windows_encoded", in: "file:///c%3A/Users/my%20repo/a+b.go", want: "c:/Users/my repo/a+b.go"},
		{name: "file_uri_windows_localhost", in: "file://localhost/C:/Users/repo/a.go", want: "C:/Users/repo/a.go"},
		{name: "file_uri_windows_two_slashes", in: "file://C:/Users/repo/a.go", want: "C:/Users/repo/a.go"},
		{name: "file_uri_windows_fragment", in: "file:///C:/Users/repo/a.go#L10-L20", want: "C:/Users/repo/a.go"},
		{name: "file_uri_windows_invalid_escape", in: "file:///C:/Users/100%/a.go", want: "C:/Users/100%/a.go"},
		{name: "file_uri_unix", in: "file:///tmp/unix.go", want: "/tmp/unix.go"},
		{name: "file_uri_unix_localhost", in: "file://localhost/tmp/unix.go", want: "/tmp/unix.go"},
		{name: "unix_abs", in: "/tmp/unix.go", want: "/tmp/unix.go"},
		{name: "unix_usr_bin", in: "/usr/bin", want: "/usr/bin"},
		{name: "unix_single_letter_dir_no_colon", in: "/c/foo", want: "/c/foo"},
		{name: "unix_colon_filename", in: "/a:b", want: "/a:b"},
		{name: "windows_native", in: `C:\Users\repo\a.go`, want: `C:\Users\repo\a.go`},
		{name: "relative_path", in: "pkg/a.go", want: "pkg/a.go"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeACPPath(tc.in); got != tc.want {
				t.Fatalf("normalizeACPPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizeDiffPathAndIsWithinWorktree_ACPWindowsAndUnixPaths(t *testing.T) {
	diffCases := []struct {
		name     string
		worktree string
		target   string
		want     string
	}{
		{
			name:     "windows_leading_slash_drive",
			worktree: `C:\repo`,
			target:   "/C:/repo/pkg/a.go",
			want:     "pkg/a.go",
		},
		{
			name:     "windows_file_uri",
			worktree: `C:\Users\mysta\Documents\skein`,
			target:   "file:///C:/Users/mysta/Documents/skein/internal/adapter/acp/diff.go",
			want:     "internal/adapter/acp/diff.go",
		},
		{
			name:     "windows_case_folded_root_preserves_relative_case",
			worktree: `C:\Users\Mysta\Repo`,
			target:   "/c:/users/mysta/repo/Pkg/MyFile.go",
			want:     "Pkg/MyFile.go",
		},
		{
			name:     "windows_relative_target",
			worktree: `C:\repo`,
			target:   `pkg\a.go`,
			want:     "pkg/a.go",
		},
		{
			name:     "windows_outside_target_strips_drive",
			worktree: `C:\repo`,
			target:   "/D:/other/a.go",
			want:     "other/a.go",
		},
		{
			name:     "unix_abs_target",
			worktree: "/tmp/repo",
			target:   "/tmp/repo/pkg/a.go",
			want:     "pkg/a.go",
		},
		{
			name:     "unix_file_uri_target",
			worktree: "/tmp/repo",
			target:   "file:///tmp/repo/pkg/a.go",
			want:     "pkg/a.go",
		},
	}

	for _, tc := range diffCases {
		t.Run("diff/"+tc.name, func(t *testing.T) {
			if got := normalizeDiffPath(tc.worktree, tc.target); got != tc.want {
				t.Fatalf("normalizeDiffPath(%q, %q) = %q, want %q", tc.worktree, tc.target, got, tc.want)
			}
		})
	}

	withinCases := []struct {
		name     string
		worktree string
		target   string
		want     bool
	}{
		{name: "win_leading_slash_inside", worktree: `C:\repo`, target: "/C:/repo/pkg/a.go", want: true},
		{name: "win_file_uri_inside", worktree: `C:\repo`, target: "file:///C:/repo/pkg/a.go", want: true},
		{name: "win_case_insensitive_inside", worktree: `C:\Users\Mysta\Repo`, target: "/c:/users/mysta/repo/pkg/a.go", want: true},
		{name: "win_relative_inside", worktree: `C:\repo`, target: `pkg\a.go`, want: true},
		{name: "win_prefix_collision_outside", worktree: `C:\repo`, target: "/C:/repo2/pkg/a.go", want: false},
		{name: "win_different_drive_outside", worktree: `C:\repo`, target: "/D:/repo/pkg/a.go", want: false},
		{name: "win_parent_escape_outside", worktree: `C:\repo`, target: `..\outside.go`, want: false},
		{name: "win_unix_rooted_outside", worktree: `C:\repo`, target: "/etc/passwd", want: false},
		{name: "unix_abs_inside", worktree: "/tmp/repo", target: "/tmp/repo/pkg/a.go", want: true},
		{name: "unix_file_uri_inside", worktree: "/tmp/repo", target: "file:///tmp/repo/pkg/a.go", want: true},
		{name: "unix_relative_inside", worktree: "/tmp/repo", target: "pkg/a.go", want: true},
		{name: "unix_outside_abs", worktree: "/tmp/repo", target: "/etc/passwd", want: false},
		{name: "unix_prefix_collision_outside", worktree: "/tmp/repo", target: "/tmp/repo2/a.go", want: false},
		{name: "unix_parent_escape_outside", worktree: "/tmp/repo", target: "../outside.go", want: false},
		{name: "unix_windows_drive_outside", worktree: "/tmp/repo", target: "/C:/tmp/repo/a.go", want: false},
	}

	for _, tc := range withinCases {
		t.Run("within/"+tc.name, func(t *testing.T) {
			if got := isWithinWorktree(tc.worktree, tc.target); got != tc.want {
				t.Fatalf("isWithinWorktree(%q, %q) = %v, want %v", tc.worktree, tc.target, got, tc.want)
			}
		})
	}
}

func TestACPPathNormalizationAndDeduplicationHelpers(t *testing.T) {
	t.Run("collectApprovalPaths_deduplicates_slash_and_case_variants", func(t *testing.T) {
		got := collectApprovalPaths(
			[]acp.ToolCallLocation{
				{Path: `C:\Users\repo\a.go`},
				{Path: "/C:/Users/repo/a.go"},
			},
			[]acp.ToolCallContentDiff{
				{Path: "file:///c:/users/repo/a.go"},
				{Path: "/C:/Users/repo/b.go"},
			},
			[]string{
				`C:\Users\repo\a.go`,
				`c:\users\repo\b.go`,
				"file:///tmp/unix.go",
				"/tmp/unix.go",
			},
		)
		want := []string{
			`C:\Users\repo\a.go`,
			"C:/Users/repo/b.go",
			"/tmp/unix.go",
		}
		if !slices.Equal(got, want) {
			t.Fatalf("collectApprovalPaths() = %#v, want %#v", got, want)
		}

		// Preserves the first normalized path form when /C:/... comes first.
		reversed := collectApprovalPaths(
			[]acp.ToolCallLocation{{Path: "/C:/Users/repo/a.go"}},
			nil,
			[]string{`C:\Users\repo\a.go`},
		)
		if !slices.Equal(reversed, []string{"C:/Users/repo/a.go"}) {
			t.Fatalf("collectApprovalPaths(reversed) = %#v, want [C:/Users/repo/a.go]", reversed)
		}
	})

	t.Run("mapACPLocations_normalizes_and_deduplicates", func(t *testing.T) {
		line10 := int64(10)
		line25 := int64(25)
		got := mapACPLocations([]acp.ToolCallLocation{
			{Path: `C:\Users\repo\a.go`, Line: &line10},
			{Path: "/C:/Users/repo/a.go", Line: &line10},
			{Path: "file:///C:/Users/repo/a.go", Line: &line25},
			{Path: "file:///tmp/unix.go"},
			{Path: "   "},
		})
		want := []protocol.FileLocation{
			{Path: `C:\Users\repo\a.go`, StartLine: 10},
			{Path: "C:/Users/repo/a.go", StartLine: 25},
			{Path: "/tmp/unix.go", StartLine: 0},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("mapACPLocations() = %#v, want %#v", got, want)
		}
	})

	t.Run("inspectToolCallContents_normalizes_diff_paths", func(t *testing.T) {
		origDiff := acp.ToolCallContentDiff{
			Path:    "/C:/Users/repo/pkg/a.go",
			OldText: acp.Ptr("line1\n"),
			NewText: "line1\nline2\n",
		}
		contents := []acp.ToolCallContent{{Diff: &origDiff}}
		diffs, _, add, del := inspectToolCallContents(contents)
		if len(diffs) != 1 {
			t.Fatalf("expected 1 diff, got %d", len(diffs))
		}
		if diffs[0].Path != "C:/Users/repo/pkg/a.go" {
			t.Fatalf("diffs[0].Path = %q, want %q", diffs[0].Path, "C:/Users/repo/pkg/a.go")
		}
		if origDiff.Path != "/C:/Users/repo/pkg/a.go" {
			t.Fatalf("inspectToolCallContents mutated caller diff path to %q", origDiff.Path)
		}
		if add != 1 || del != 0 {
			t.Fatalf("expected +1 -0, got +%d -%d", add, del)
		}
	})

	t.Run("inspectRawToolInput_and_title_normalization", func(t *testing.T) {
		raw := json.RawMessage(`{
			"cwd": "file:///C:/Users/repo",
			"path": "/C:/Users/repo/a.go",
			"filePath": "C:\\Users\\repo\\a.go",
			"paths": ["file:///C:/Users/repo/a.go", "/C:/Users/repo/b.go"]
		}`)
		_, cwd, paths, _ := inspectRawToolInput(raw)
		if cwd != "C:/Users/repo" {
			t.Fatalf("inspectRawToolInput cwd = %q, want %q", cwd, "C:/Users/repo")
		}
		wantPaths := []string{"C:/Users/repo/a.go", "C:/Users/repo/b.go"}
		if !slices.Equal(paths, wantPaths) {
			t.Fatalf("inspectRawToolInput paths = %#v, want %#v", paths, wantPaths)
		}

		titleCases := [][2]string{
			{"Edit /C:/Users/repo/a.go", "Edit C:/Users/repo/a.go"},
			{"Edit file:///C:/Users/repo/a.go", "Edit C:/Users/repo/a.go"},
			{"/C:/Users/my repo/a.go", "C:/Users/my repo/a.go"},
			{"Read /tmp/unix.go", "Read /tmp/unix.go"},
			{"Fetch https://example.com/C:/x", "Fetch https://example.com/C:/x"},
		}
		for _, tc := range titleCases {
			if got := normalizeACPTitle(tc[0]); got != tc[1] {
				t.Errorf("normalizeACPTitle(%q) = %q, want %q", tc[0], got, tc[1])
			}
		}
	})
}

func TestACPBridgeNormalizesAndDeduplicatesWindowsLeadingSlashPathsEndToEnd(t *testing.T) {
	sink := newRecordingSink()
	worktree := `C:\Users\mysta\Documents\skein`
	sh := &sessionHandle{
		cfg: adapter.SessionConfig{
			SessionID:    "sess-acp-win-paths",
			WorktreePath: worktree,
			Sink:         sink,
		},
		cwd:   worktree,
		tools: make(map[string]*trackedToolCall),
		diffs: newDiffTracker(worktree),
	}
	bridge := &acpClientBridge{session: sh}

	editName := "edit_file"
	line5 := int64(5)
	if err := bridge.SessionUpdate(context.Background(), acp.SessionNotification{
		SessionId: "ses_win",
		Update: acp.SessionUpdate{
			ToolCall: &acp.SessionUpdateToolCall{
				SessionUpdate: "tool_call",
				ToolCallId:    "call-win-1",
				Title:         "Edit /C:/Users/mysta/Documents/skein/internal/foo.go",
				Name:          &editName,
				Kind:          acp.ToolKindEdit,
				Status:        acp.ToolCallStatusInProgress,
				Locations: []acp.ToolCallLocation{
					{Path: `C:\Users\mysta\Documents\skein\internal\foo.go`, Line: &line5},
					{Path: "/C:/Users/mysta/Documents/skein/internal/foo.go", Line: &line5},
				},
				RawInput: json.RawMessage(`{"file_path":"file:///C:/Users/mysta/Documents/skein/internal/foo.go"}`),
			},
		},
	}); err != nil {
		t.Fatalf("SessionUpdate(ToolCall): %v", err)
	}

	oldText := "package internal\nconst v = 1\n"
	newText := "package internal\nconst v = 2\n"
	if err := bridge.SessionUpdate(context.Background(), acp.SessionNotification{
		SessionId: "ses_win",
		Update: acp.SessionUpdate{
			ToolCallUpdate: &acp.SessionToolCallUpdate{
				SessionUpdate: "tool_call_update",
				ToolCallId:    "call-win-1",
				Title:         acp.PatchSet("Edited file:///C:/Users/mysta/Documents/skein/internal/foo.go"),
				Status:        acp.PatchSet(acp.ToolCallStatusCompleted),
				Locations: acp.PatchSet([]acp.ToolCallLocation{
					{Path: "/C:/Users/mysta/Documents/skein/internal/foo.go", Line: &line5},
					{Path: `C:\Users\mysta\Documents\skein\internal\foo.go`, Line: &line5},
				}),
				Content: acp.PatchSet([]acp.ToolCallContent{
					acp.ToolDiffContent("/C:/Users/mysta/Documents/skein/internal/foo.go", newText, oldText),
				}),
			},
		},
	}); err != nil {
		t.Fatalf("SessionUpdate(ToolCallUpdate): %v", err)
	}

	evs := sink.snapshot()
	var (
		started *protocol.ToolCallPayload
		updated *protocol.ToolCallUpdatePayload
		workLog []protocol.WorkLogPayload
		diffEv  *protocol.DiffUpdatedPayload
	)
	for _, ev := range evs {
		switch ev.typ {
		case protocol.EventToolCallStarted:
			p := ev.payload.(protocol.ToolCallPayload)
			started = &p
		case protocol.EventToolCallUpdated:
			p := ev.payload.(protocol.ToolCallUpdatePayload)
			updated = &p
		case protocol.EventWorkLogEntry:
			workLog = append(workLog, ev.payload.(protocol.WorkLogPayload))
		case protocol.EventDiffUpdated:
			p := ev.payload.(protocol.DiffUpdatedPayload)
			diffEv = &p
		}
	}

	if started == nil || len(started.Locations) != 1 || started.Locations[0].Path != `C:\Users\mysta\Documents\skein\internal\foo.go` {
		t.Fatalf("unexpected ToolCallStarted locations: %+v", started)
	}
	if updated == nil || len(updated.Locations) != 1 || updated.Locations[0].Path != "C:/Users/mysta/Documents/skein/internal/foo.go" {
		t.Fatalf("unexpected ToolCallUpdated locations: %+v", updated)
	}
	if len(workLog) != 2 {
		t.Fatalf("expected 2 WorkLogEntry events (start + done), got %d", len(workLog))
	}
	if workLog[0].Title != "Edit C:/Users/mysta/Documents/skein/internal/foo.go" {
		t.Fatalf("start WorkLog title = %q", workLog[0].Title)
	}
	if !slices.Equal(workLog[0].FilePaths, []string{`C:\Users\mysta\Documents\skein\internal\foo.go`}) {
		t.Fatalf("start WorkLog FilePaths = %#v, want 1 deduplicated path", workLog[0].FilePaths)
	}
	if workLog[1].Title != "Edited C:/Users/mysta/Documents/skein/internal/foo.go" {
		t.Fatalf("done WorkLog title = %q", workLog[1].Title)
	}
	if !slices.Equal(workLog[1].FilePaths, []string{"C:/Users/mysta/Documents/skein/internal/foo.go"}) {
		t.Fatalf("done WorkLog FilePaths = %#v, want 1 deduplicated path", workLog[1].FilePaths)
	}
	if diffEv == nil || len(diffEv.Files) != 1 || diffEv.Files[0].Path != "internal/foo.go" {
		t.Fatalf("unexpected DiffUpdatedPayload: %+v", diffEv)
	}
	if !strings.Contains(diffEv.Patch, "diff --git a/internal/foo.go b/internal/foo.go") {
		t.Fatalf("expected clean relative diff header, got:\n%s", diffEv.Patch)
	}
}

func TestACPBuildPromptBlocksRoleAttachmentNeverReadsDisk(t *testing.T) {
	workDir := t.TempDir()
	// Create an on-disk file literally named "task" to verify ContextAttachmentRole
	// NEVER opens workspace files or emits file:// ResourceBlocks/ResourceLinks.
	if err := os.WriteFile(filepath.Join(workDir, "task"), []byte("TOP_SECRET_DISK_FILE"), 0o600); err != nil {
		t.Fatalf("write decoy task file: %v", err)
	}

	req := adapter.TurnRequest{
		TurnID: "turn-role-mention",
		Prompt: "First design the API, then ask @task to implement tests",
		Attachments: []protocol.ContextAttachment{
			{
				Kind:    protocol.ContextAttachmentRole,
				Path:    "task",
				Content: `<skein_mentioned_role name="task" harness="droid" model="deepseek-v4.1-flash-1017" ephemeral="true"><dispatch>Delegate via skeind peer spawn --role task --wait.</dispatch></skein_mentioned_role>`,
			},
			{
				Kind:    protocol.ContextAttachmentRole,
				Path:    "task",
				Content: "",
			},
		},
	}

	for _, embedded := range []bool{true, false} {
		t.Run(fmt.Sprintf("EmbeddedContext=%v", embedded), func(t *testing.T) {
			blocks := buildPromptBlocks(workDir, acp.PromptCapabilities{
				EmbeddedContext: embedded,
				Image:           true,
			}, req)

			if len(blocks) != 3 {
				t.Fatalf("expected 3 blocks (2 role attachments + prompt), got %d", len(blocks))
			}

			for i := 0; i < 2; i++ {
				if blocks[i].Resource != nil || blocks[i].ResourceLink != nil || blocks[i].Image != nil || blocks[i].Text == nil {
					t.Fatalf("role attachment[%d] must be XML TextBlock (EmbeddedContext=%v), got %+v", i, embedded, blocks[i])
				}
				txt := blocks[i].Text.Text
				if strings.Contains(txt, "TOP_SECRET_DISK_FILE") || strings.Contains(txt, "file://") {
					t.Fatalf("role attachment[%d] must NEVER read disk or emit file:// URI, got: %q", i, txt)
				}
				if !strings.Contains(txt, `<context_attachment kind="role" path="task">`) {
					t.Fatalf("role attachment[%d] missing expected XML header, got: %q", i, txt)
				}
			}
			if !strings.Contains(blocks[0].Text.Text, `<skein_mentioned_role name="task"`) {
				t.Fatalf("hydrated role attachment content lost: %q", blocks[0].Text.Text)
			}
			if blocks[1].Text.Text != `<context_attachment kind="role" path="task"></context_attachment>` {
				t.Fatalf("empty-content role attachment must not read disk file 'task', got: %q", blocks[1].Text.Text)
			}
		})
	}
}

func TestACPToolUseDotAndWhitespaceFillerSuppression(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	worktree := t.TempDir()
	agent := newMockACPAgent()
	var turnCounter atomic.Int32

	agent.promptHandler = func(pCtx context.Context, a *mockACPAgent, params acp.PromptRequest) (acp.PromptResponse, error) {
		n := turnCounter.Add(1)
		conn := a.peer()
		sid := params.SessionId

		switch n {
		case 1:
			// Thought -> "." filler before ToolCall 1 -> whitespace before ToolCall 2 -> ".gitignore updated."
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentThoughtText("Inspecting repository..."),
			})
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentMessageText("."),
			})
			toolRead := "read_file"
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_1",
						Title:         "Read go.mod",
						Name:          &toolRead,
						Kind:          acp.ToolKindRead,
						Status:        acp.ToolCallStatusCompleted,
					},
				},
			})
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentMessageText("\n  \n"),
			})
			toolExec := "bash"
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update: acp.SessionUpdate{
					ToolCall: &acp.SessionUpdateToolCall{
						SessionUpdate: "tool_call",
						ToolCallId:    "call_2",
						Title:         "Run tests",
						Name:          &toolExec,
						Kind:          acp.ToolKindExecute,
						Status:        acp.ToolCallStatusCompleted,
					},
				},
			})
			// Leading dot followed by real prose must flush losslessly.
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentMessageText("."),
			})
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentMessageText("gitignore updated."),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil

		case 2:
			// Genuine standalone final "." reply with no tool calls must be preserved.
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentMessageText("."),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil

		default:
			// Pure whitespace turn must still be suppressed.
			_ = conn.SessionUpdate(pCtx, acp.SessionNotification{
				SessionId: sid,
				Update:    acp.UpdateAgentMessageText("\n \t\n"),
			})
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		}
	}

	sink := newRecordingSink()
	d := NewOpenCodeDriver("").(*Driver)
	d.testTransportFactory = func(context.Context, adapter.SessionConfig, []string) (sessionTransport, error) {
		return newPipeTransport(agent), nil
	}

	handle, err := d.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-acp-filler",
		WorktreePath: worktree,
		Sink:         sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	// Turn 1
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-1", Prompt: "Check repo"}); err != nil {
		t.Fatalf("Turn 1 StartTurn failed: %v", err)
	}
	evs1 := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-1" {
				return true
			}
		}
		return false
	})

	var turn1Completed []string
	var turn1Deltas strings.Builder
	for _, ev := range evs1 {
		switch ev.typ {
		case protocol.EventMessageDelta:
			p := ev.payload.(protocol.MessageDeltaPayload)
			turn1Deltas.WriteString(p.Delta)
		case protocol.EventMessageCompleted:
			p := ev.payload.(protocol.MessageCompletedPayload)
			turn1Completed = append(turn1Completed, p.Content)
		}
	}
	if !slices.Equal(turn1Completed, []string{".gitignore updated."}) {
		t.Fatalf("Turn 1 completed messages = %#v, want [\".gitignore updated.\"]", turn1Completed)
	}
	if turn1Deltas.String() != ".gitignore updated." {
		t.Fatalf("Turn 1 streamed deltas = %q, want \".gitignore updated.\"", turn1Deltas.String())
	}

	// Turn 2: standalone "." without tool calls is preserved
	sink.reset()
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-2", Prompt: "Reply with a single dot"}); err != nil {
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
	var turn2Completed []string
	for _, ev := range evs2 {
		if ev.typ == protocol.EventMessageCompleted {
			p := ev.payload.(protocol.MessageCompletedPayload)
			turn2Completed = append(turn2Completed, p.Content)
		}
	}
	if !slices.Equal(turn2Completed, []string{"."}) {
		t.Fatalf("Turn 2 completed messages = %#v, want [\".\"]", turn2Completed)
	}

	// Turn 3: pure whitespace is suppressed
	sink.reset()
	if err := handle.StartTurn(ctx, adapter.TurnRequest{TurnID: "turn-3", Prompt: "Whitespace only"}); err != nil {
		t.Fatalf("Turn 3 StartTurn failed: %v", err)
	}
	evs3 := sink.waitFor(t, 5*time.Second, func(evs []recordedEvent) bool {
		for _, e := range evs {
			if e.typ == protocol.EventTurnCompleted && e.turnID == "turn-3" {
				return true
			}
		}
		return false
	})
	for _, ev := range evs3 {
		if ev.typ == protocol.EventMessageDelta || ev.typ == protocol.EventMessageCompleted {
			t.Fatalf("Turn 3 should suppress whitespace-only messages, got %s: %+v", ev.typ, ev.payload)
		}
	}
}
