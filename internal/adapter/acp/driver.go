// Package acp implements the unified Agent Client Protocol (ACP v1) harness
// adapter for OpenCode (`opencode acp`) and Antigravity (`agy acp --stdio --disable-telemetry`).
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI package.
//   - Strict Antigravity compliance: every Antigravity spawn site obtains CLI arguments
//     from adapter.AntigravityACPArgs() and enforces adapter.ValidateAntigravityArgs(args)
//     before spawning; `-p` and `--print` are unconditionally blocked.
package acp

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultProbeTimeout     = 3 * time.Second
	defaultHandshakeTimeout = 15 * time.Second
	defaultCloseTimeout     = 4 * time.Second
	probeMaxOutputBytes     = 8 * 1024
	stderrDiagnosticBytes   = 4 * 1024
)

type harnessProfile struct {
	kind        protocol.HarnessKind
	baseName    string
	displayName string
	defaultEnv  map[string]string
}

var (
	openCodeProfile = harnessProfile{
		kind:        protocol.HarnessOpenCode,
		baseName:    "opencode",
		displayName: "OpenCode",
		defaultEnv: map[string]string{
			"OPENCODE_DISABLE_AUTOUPDATE": "1",
		},
	}

	antigravityProfile = harnessProfile{
		kind:        protocol.HarnessAntigravity,
		baseName:    "agy",
		displayName: "Antigravity",
		defaultEnv:  nil,
	}
)

// sessionTransport abstracts the stdio streams and lifecycle of either a real
// adapter.ManagedProcess or an in-memory io.Pipe pair in unit tests.
type sessionTransport interface {
	Stdin() io.WriteCloser
	Stdout() io.ReadCloser
	StderrTail(maxBytes int) string
	Done() <-chan struct{}
	Close(ctx context.Context) error
}

// Driver implements adapter.Driver for an ACP v1 harness (OpenCode or Antigravity).
type Driver struct {
	profile        harnessProfile
	binaryOverride string

	// Internal test hooks (unexported; accessible only within package acp tests).
	// Note: ValidateAntigravityArgs is ALWAYS enforced unconditionally before any
	// transport or subprocess is created, even when test hooks are configured.
	testArgsOverride     []string
	testProbeEnv         map[string]string
	testSpawnAttempted   func(binary string, args []string)
	testTransportFactory func(ctx context.Context, cfg adapter.SessionConfig, args []string) (sessionTransport, error)
}

var (
	_ adapter.Driver             = (*Driver)(nil)
	_ adapter.SessionForkStarter = (*Driver)(nil)
)

// NewOpenCodeDriver constructs an ACP adapter.Driver for OpenCode (`opencode acp`).
func NewOpenCodeDriver(binaryOverride string) adapter.Driver {
	return &Driver{
		profile:        openCodeProfile,
		binaryOverride: strings.TrimSpace(binaryOverride),
	}
}

// NewAntigravityDriver constructs a compliance-locked ACP adapter.Driver for
// Antigravity (`agy acp --stdio --disable-telemetry`).
func NewAntigravityDriver(binaryOverride string) adapter.Driver {
	return &Driver{
		profile:        antigravityProfile,
		binaryOverride: strings.TrimSpace(binaryOverride),
	}
}

// Kind returns the canonical protocol.HarnessKind served by this driver.
func (d *Driver) Kind() protocol.HarnessKind {
	return d.profile.kind
}

// Probe locates the harness executable and runs a read-only `<bin> --version` check.
func (d *Driver) Probe(ctx context.Context) (protocol.HarnessInfo, error) {
	info := protocol.HarnessInfo{
		Kind:         d.profile.kind,
		DisplayName:  d.profile.displayName,
		Available:    false,
		Capabilities: baselineCapabilities(),
		Models:       defaultModelsFor(d.profile.kind),
	}
	if err := ctx.Err(); err != nil {
		return info, err
	}

	binPath, err := adapter.ResolveHarnessBinary(
		d.binaryOverride,
		d.profile.baseName,
		fallbackDirsFor(d.profile.kind),
	)
	if err != nil {
		if d.binaryOverride != "" {
			return info, err
		}
		return info, nil
	}
	info.BinaryPath = binPath

	probeCtx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()

	version, ok := d.runVersionProbe(probeCtx, binPath)
	if !ok {
		return info, nil
	}
	info.Available = true
	info.Version = version
	return info, nil
}

func (d *Driver) runVersionProbe(ctx context.Context, binPath string) (string, bool) {
	// Strictly read-only version flag; NEVER -p or --print.
	probeArgs := []string{"--version"}
	for _, a := range probeArgs {
		if a == "-p" || a == "--print" || strings.HasPrefix(a, "-p=") || strings.HasPrefix(a, "--print=") {
			return "", false
		}
	}

	env := adapter.BuildHeadlessEnv(d.profile.defaultEnv, d.testProbeEnv)
	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: binPath,
		Args:   probeArgs,
		Env:    env,
	})
	if err != nil {
		return "", false
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_ = proc.Close(closeCtx)
	}()

	type readResult struct {
		out []byte
		err error
	}
	readCh := make(chan readResult, 1)
	go func() {
		b, rErr := io.ReadAll(io.LimitReader(proc.Stdout(), probeMaxOutputBytes))
		readCh <- readResult{out: b, err: rErr}
	}()

	select {
	case <-ctx.Done():
		return "", false
	case res := <-readCh:
		if res.err != nil {
			return "", false
		}
		select {
		case <-ctx.Done():
			return "", false
		case <-proc.Done():
		}
		if proc.WaitErr() != nil {
			return "", false
		}
		ver := parseVersionString(string(res.out))
		if ver == "" {
			ver = parseVersionString(proc.StderrTail(512))
		}
		return ver, true
	}
}

// StartSession spawns an isolated ACP subprocess (or test transport), executes the
// ACP v1 handshake + session setup/resumption/forking, and returns a live SessionHandle.
func (d *Driver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := cfg.ValidateTokens(); err != nil {
		return nil, err
	}

	cwd, err := resolveSessionCwd(cfg.WorktreePath)
	if err != nil {
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"invalid session worktree path: "+err.Error(),
			map[string]any{"worktree_path": cfg.WorktreePath},
		)
	}

	args, err := d.buildSessionArgs(cwd)
	if err != nil {
		return nil, err
	}

	var transport sessionTransport
	if d.testTransportFactory != nil {
		if d.testSpawnAttempted != nil {
			d.testSpawnAttempted("in-memory-pipe", slices.Clone(args))
		}
		transport, err = d.testTransportFactory(ctx, cfg, slices.Clone(args))
		if err != nil {
			return nil, err
		}
	} else {
		transport, err = d.spawnSubprocessTransport(cfg, cwd, args)
		if err != nil {
			return nil, err
		}
	}

	handle, err := startACPSession(ctx, d.profile, cfg, cwd, transport)
	if err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), defaultCloseTimeout)
		defer cancel()
		_ = transport.Close(closeCtx)
		return nil, err
	}
	return handle, nil
}

// StartForkedSession implements adapter.SessionForkStarter by validating
// cfg.ForkSourceToken and delegating to StartSession so all transport setup and
// Antigravity compliance gates execute identically.
func (d *Driver) StartForkedSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := cfg.ValidateForkConfig(); err != nil {
		return nil, err
	}
	return d.StartSession(ctx, cfg)
}

func (d *Driver) buildSessionArgs(cwd string) ([]string, error) {
	var args []string
	switch d.profile.kind {
	case protocol.HarnessAntigravity:
		args = adapter.AntigravityACPArgs()
		if d.testArgsOverride != nil {
			args = slices.Clone(d.testArgsOverride)
		}
		// NON-NEGOTIABLE COMPLIANCE GATE (#1): reject -p/--print or non-acp/telemetry args immediately.
		if err := adapter.ValidateAntigravityArgs(args); err != nil {
			return nil, err
		}
	case protocol.HarnessOpenCode:
		args = []string{"acp", "--cwd", cwd}
		if d.testArgsOverride != nil {
			args = slices.Clone(d.testArgsOverride)
		}
	default:
		return nil, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"unsupported ACP harness kind",
			map[string]any{"kind": string(d.profile.kind)},
		)
	}
	return args, nil
}

func (d *Driver) spawnSubprocessTransport(cfg adapter.SessionConfig, cwd string, args []string) (sessionTransport, error) {
	// NON-NEGOTIABLE COMPLIANCE GATE (#2): immediately prior to process resolution & spawn.
	if d.profile.kind == protocol.HarnessAntigravity {
		if err := adapter.ValidateAntigravityArgs(args); err != nil {
			return nil, err
		}
	}

	override := d.binaryOverride
	if strings.TrimSpace(cfg.BinaryOverride) != "" {
		override = strings.TrimSpace(cfg.BinaryOverride)
	}
	binPath, err := adapter.ResolveHarnessBinary(override, d.profile.baseName, fallbackDirsFor(d.profile.kind))
	if err != nil {
		return nil, err
	}

	if d.testSpawnAttempted != nil {
		d.testSpawnAttempted(binPath, slices.Clone(args))
	}

	env := adapter.BuildHeadlessEnv(d.profile.defaultEnv, cfg.ExtraEnv)
	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: binPath,
		Args:   args,
		Dir:    cwd,
		Env:    env,
	})
	if err != nil {
		var rpcErr *protocol.RPCError
		if errors.As(err, &rpcErr) {
			return nil, rpcErr
		}
		return nil, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			"failed to spawn ACP harness subprocess: "+err.Error(),
			map[string]any{"binary": binPath, "harness": string(d.profile.kind)},
		)
	}
	return proc, nil
}

func baselineCapabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            false,
		CanFork:             true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

func defaultModelsFor(kind protocol.HarnessKind) []protocol.ModelInfo {
	switch kind {
	case protocol.HarnessOpenCode:
		return []protocol.ModelInfo{
			{
				ID:              "anthropic/claude-sonnet-4-5",
				DisplayName:     "Claude Sonnet 4.5",
				Provider:        "Anthropic",
				ReasoningEffort: "medium",
				Efforts:         []string{"low", "medium", "high"},
				Default:         true,
			},
			{
				ID:              "anthropic/claude-opus-4-6",
				DisplayName:     "Claude Opus 4.6",
				Provider:        "Anthropic",
				ReasoningEffort: "high",
				Efforts:         []string{"low", "medium", "high", "max"},
			},
			{
				ID:              "openai/gpt-5.3-codex",
				DisplayName:     "GPT-5.3 Codex",
				Provider:        "OpenAI",
				ReasoningEffort: "high",
				Efforts:         []string{"low", "medium", "high", "xhigh"},
			},
			{
				ID:          "opencode/big-pickle",
				DisplayName: "Big Pickle",
				Provider:    "OpenCode",
			},
		}
	case protocol.HarnessAntigravity:
		return []protocol.ModelInfo{
			{
				ID:              "gemini-4-neon",
				DisplayName:     "Gemini 4 Neon",
				Provider:        "Google",
				ReasoningEffort: "high",
				Efforts:         []string{"low", "medium", "high", "xhigh"},
				Default:         true,
			},
			{
				ID:              "gemini-4-carbon",
				DisplayName:     "Gemini 4 Carbon",
				Provider:        "Google",
				ReasoningEffort: "high",
				Efforts:         []string{"low", "medium", "high"},
			},
			{
				ID:              "claude-sonnet-4-6",
				DisplayName:     "Claude Sonnet 4.6",
				Provider:        "Anthropic",
				ReasoningEffort: "medium",
				Efforts:         []string{"low", "medium", "high"},
			},
		}
	default:
		return nil
	}
}

func resolveSessionCwd(worktreePath string) (string, error) {
	trimmed := strings.TrimSpace(worktreePath)
	if trimmed == "" {
		return os.Getwd()
	}
	return filepath.Abs(trimmed)
}

func parseVersionString(raw string) string {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func fallbackDirsFor(kind protocol.HarnessKind) []string {
	home, _ := os.UserHomeDir()
	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")

	var dirs []string
	add := func(p string) {
		if strings.TrimSpace(p) != "" {
			dirs = append(dirs, p)
		}
	}

	switch kind {
	case protocol.HarnessOpenCode:
		if home != "" {
			add(filepath.Join(home, ".opencode", "bin"))
		}
		if runtime.GOOS == "windows" {
			if localAppData != "" {
				add(filepath.Join(localAppData, "opencode", "bin"))
			}
			if appData != "" {
				add(filepath.Join(appData, "npm"))
			}
		} else {
			add("/opt/homebrew/bin")
			add("/usr/local/bin")
		}
	case protocol.HarnessAntigravity:
		if home != "" {
			add(filepath.Join(home, ".local", "bin"))
		}
		switch runtime.GOOS {
		case "windows":
			if localAppData != "" {
				add(filepath.Join(localAppData, "agy", "bin"))
				add(filepath.Join(localAppData, "Programs", "Antigravity", "bin"))
			}
		case "darwin":
			add("/Applications/Antigravity.app/Contents/Resources/app/bin")
			add("/opt/homebrew/bin")
			add("/usr/local/bin")
		default:
			add("/usr/local/bin")
			add("/usr/bin")
		}
	}
	return dirs
}
