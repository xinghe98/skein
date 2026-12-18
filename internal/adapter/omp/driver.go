package omp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultProbeTimeout     = 5 * time.Second
	defaultDiscoveryTimeout = 25 * time.Second
)

// Driver implements adapter.Driver, adapter.ModelDiscoverer, adapter.CommandDiscoverer,
// and adapter.QuotaFetcher for OMP (`omp --mode rpc` / `omp usage --json`).
type Driver struct {
	binaryOverride  string
	testQuotaRunner func(ctx context.Context, bin string, args []string) ([]byte, string, error)
}

var (
	_ adapter.Driver            = (*Driver)(nil)
	_ adapter.ModelDiscoverer   = (*Driver)(nil)
	_ adapter.CommandDiscoverer = (*Driver)(nil)
)

func init() {
	adapter.RegisterDriverFactory(protocol.HarnessOMP, func(opts adapter.DriverBuildOptions) adapter.Driver {
		return NewDriver(opts.BinaryOverride)
	})
}

// NewDriver constructs an OMP adapter.Driver with an optional binary path override.
func NewDriver(binaryOverride string) adapter.Driver {
	return &Driver{
		binaryOverride: strings.TrimSpace(binaryOverride),
	}
}

// Kind returns protocol.HarnessOMP.
func (d *Driver) Kind() protocol.HarnessKind {
	return protocol.HarnessOMP
}

// Probe locates the `omp` executable, runs `<bin> --version`, and returns static baseline capabilities.
func (d *Driver) Probe(ctx context.Context) (protocol.HarnessInfo, error) {
	info := protocol.HarnessInfo{
		Kind:         protocol.HarnessOMP,
		DisplayName:  "OMP",
		Available:    false,
		Capabilities: ompBaselineCapabilities(),
	}

	binPath, err := adapter.ResolveHarnessBinary(d.binaryOverride, "omp", ompFallbackDirs())
	if err != nil {
		return info, err
	}
	info.BinaryPath = binPath

	probeCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		probeCtx, cancel = context.WithTimeout(ctx, defaultProbeTimeout)
		defer cancel()
	}

	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: binPath,
		Args:   []string{"--version"},
		Env:    adapter.BuildHeadlessEnv(map[string]string{"PI_NO_TITLE": "1"}, nil),
	})
	if err != nil {
		return info, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("failed to launch omp --version: %v", err),
			map[string]any{"binary": binPath},
		)
	}

	type readResult struct {
		out []byte
		err error
	}
	readCh := make(chan readResult, 1)
	go func() {
		b, rErr := io.ReadAll(proc.Stdout())
		readCh <- readResult{out: b, err: rErr}
	}()

	_ = proc.Stdin().Close()

	var rawOut []byte
	select {
	case <-probeCtx.Done():
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = proc.Close(closeCtx)
		closeCancel()
		<-readCh
		return info, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("omp --version timed out or cancelled: %v", probeCtx.Err()),
			map[string]any{"binary": binPath, "stderr_tail": proc.StderrTail(4096)},
		)
	case res := <-readCh:
		if res.err != nil {
			_ = proc.Close(probeCtx)
			return info, protocol.NewRPCError(
				protocol.CodeHarnessUnavailable,
				protocol.ErrHarnessUnavailable,
				fmt.Sprintf("omp --version stdout read failed: %v", res.err),
				map[string]any{"binary": binPath, "stderr_tail": proc.StderrTail(4096)},
			)
		}
		rawOut = res.out
	}

	waitDone := proc.Done()
	select {
	case <-waitDone:
	case <-probeCtx.Done():
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = proc.Close(closeCtx)
		closeCancel()
		return info, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("omp --version did not exit cleanly: %v", probeCtx.Err()),
			map[string]any{"binary": binPath, "stderr_tail": proc.StderrTail(4096)},
		)
	}

	if waitErr := proc.WaitErr(); waitErr != nil {
		_ = proc.Close(probeCtx)
		return info, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("omp --version exited with error: %v", waitErr),
			map[string]any{"binary": binPath, "stderr_tail": proc.StderrTail(4096)},
		)
	}
	_ = proc.Close(probeCtx)

	version := firstNonEmptyLine(string(rawOut))
	info.Available = true
	info.Version = version
	return info, nil
}

// StartSession spawns an isolated `omp --mode rpc` subprocess and completes the Protocol v2 handshake.
func (d *Driver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	override := strings.TrimSpace(cfg.BinaryOverride)
	if override == "" {
		override = d.binaryOverride
	}

	binPath, err := adapter.ResolveHarnessBinary(override, "omp", ompFallbackDirs())
	if err != nil {
		return nil, err
	}

	mode := cfg.AccessMode
	if mode == "" {
		mode = protocol.AccessAsk
	}
	if err := validateAccessMode(mode); err != nil {
		return nil, err
	}

	h := newSessionHandle(binPath, cfg, mode)
	if err := h.spawnAndHandshake(ctx, mode, cfg.ResumeToken); err != nil {
		return nil, err
	}
	return h, nil
}

// DiscoveryTimeout returns the harness-appropriate timeout for dynamic OMP model discovery.
func (d *Driver) DiscoveryTimeout() time.Duration {
	return defaultDiscoveryTimeout
}

// ContextFingerprint returns a deterministic SHA-256 hash covering the resolved `omp`
// binary, `~/.omp` / `~/.pi` config & auth files, and provider API key env vars.
func (d *Driver) ContextFingerprint(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	binPath, _ := adapter.ResolveHarnessBinary(d.binaryOverride, "omp", ompFallbackDirs())
	return ompContextFingerprintForBin(binPath), nil
}

func ompContextFingerprintForBin(binPath string) string {
	var configPaths []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		configPaths = append(configPaths,
			filepath.Join(home, ".omp", "agent", "models.json"),
			filepath.Join(home, ".omp", "agent", "auth.json"),
			filepath.Join(home, ".omp", "settings.json"),
			filepath.Join(home, ".omp", "config.json"),
			filepath.Join(home, ".pi", "agent", "models.json"),
			filepath.Join(home, ".pi", "agent", "auth.json"),
			filepath.Join(home, ".pi", "settings.json"),
			filepath.Join(home, ".pi", "config.json"),
		)
	}
	envKeys := []string{
		"ANTHROPIC_API_KEY",
		"OPENAI_API_KEY",
		"GEMINI_API_KEY",
		"OPENROUTER_API_KEY",
		"XAI_API_KEY",
		"DEEPSEEK_API_KEY",
	}
	return adapter.ComputeContextFingerprint(binPath, configPaths, envKeys)
}

// DiscoverModels spawns `omp --mode rpc` (with `PI_NO_TITLE=1` and clean EOF shutdown),
// negotiates Protocol v2, queries `get_available_models` and `get_state`, and maps the
// resulting live models.
func (d *Driver) DiscoverModels(ctx context.Context) (adapter.ModelDiscoveryResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.ModelDiscoveryResult{}, classifyOMPCatalogError(ctx, err, "")
	}

	discCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		discCtx, cancel = context.WithTimeout(ctx, d.DiscoveryTimeout())
		defer cancel()
	}

	binPath, err := adapter.ResolveHarnessBinary(d.binaryOverride, "omp", ompFallbackDirs())
	if err != nil {
		return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
			Code: adapter.CatalogFailMissingExecutable,
			Err:  err,
		}
	}
	ctxHash := ompContextFingerprintForBin(binPath)

	args := []string{"--mode", "rpc"}
	if err := validateOMPArgs(args); err != nil {
		return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
			Code: adapter.CatalogFailFailed,
			Err:  err,
		}
	}

	mp, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: binPath,
		Args:   args,
		Env:    adapter.BuildHeadlessEnv(map[string]string{"PI_NO_TITLE": "1"}, nil),
	})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
				Code: adapter.CatalogFailMissingExecutable,
				Err:  err,
			}
		}
		return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
			Code: adapter.CatalogFailFailed,
			Err:  fmt.Errorf("failed to start omp --mode rpc: %w", err),
		}
	}

	p := &ompProc{
		parent:      nil,
		proc:        mp,
		reassembler: newChunkReassembler(DefaultMaxReassembledFrameBytes),
		pending:     make(map[string]*pendingRPCCall),
		readyCh:     make(chan readyFrame, 1),
		readerDone:  make(chan struct{}),
	}
	p.maxFrameBytes.Store(DefaultMaxFrameBytes)
	go p.readLoop()

	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer closeCancel()
		_ = p.gracefulClose(closeCtx)
	}()

	var ready readyFrame
	select {
	case ready = <-p.readyCh:
	case <-p.readerDone:
		select {
		case <-mp.Done():
		case <-time.After(100 * time.Millisecond):
		}
		return adapter.ModelDiscoveryResult{}, classifyOMPCatalogError(
			discCtx,
			errors.New("omp exited before emitting ready frame"),
			mp.StderrTail(4096),
		)
	case <-discCtx.Done():
		return adapter.ModelDiscoveryResult{}, classifyOMPCatalogError(discCtx, discCtx.Err(), mp.StderrTail(4096))
	}

	if ready.MaxFrameBytes > 0 {
		p.maxFrameBytes.Store(int64(ready.MaxFrameBytes))
	}

	if ready.supportsProtocolV2() {
		if _, err := p.callRPC(discCtx, "disc-proto", negotiateProtocolCmd{
			ID:              "disc-proto",
			Type:            "negotiate_protocol",
			ProtocolVersion: 2,
		}, nil); err != nil {
			return adapter.ModelDiscoveryResult{}, classifyOMPCatalogError(discCtx, err, mp.StderrTail(4096))
		}
	}

	modelsResp, err := p.callRPC(discCtx, "disc-models", simpleCmd{
		ID:   "disc-models",
		Type: "get_available_models",
	}, nil)
	if err != nil {
		return adapter.ModelDiscoveryResult{}, classifyOMPCatalogError(discCtx, err, mp.StderrTail(4096))
	}

	var state getStateData
	stateResp, stateErr := p.callRPC(discCtx, "disc-state", simpleCmd{
		ID:   "disc-state",
		Type: "get_state",
	}, nil)
	if stateErr != nil {
		catErr := classifyOMPCatalogError(discCtx, stateErr, mp.StderrTail(4096))
		var ce *adapter.CatalogError
		if errors.As(catErr, &ce) && (ce.Code == adapter.CatalogFailTimeout || ce.Code == adapter.CatalogFailAuthRequired) {
			return adapter.ModelDiscoveryResult{}, catErr
		}
	} else if len(stateResp.Data) > 0 {
		_ = json.Unmarshal(stateResp.Data, &state)
	}

	models := parseOMPAvailableModels(modelsResp.Data, state)
	return adapter.ModelDiscoveryResult{
		Models:      models,
		ContextHash: ctxHash,
		FetchedAt:   time.Now().UTC(),
	}, nil
}

// DiscoverCommands returns standard OMP built-in slash commands merged with
// workspace and user SKILL.md skills without spawning an OMP subprocess.
func (d *Driver) DiscoverCommands(ctx context.Context, cwd string) ([]protocol.SlashCommand, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return adapter.MergeSlashCommands(
		ompBuiltinCommands(),
		adapter.ScanWorkspaceSkills(cwd, ompUserSkillDirs()...),
	), nil
}

func ompBuiltinCommands() []protocol.SlashCommand {
	return []protocol.SlashCommand{
		{Name: "plan", Description: "Switch to plan mode and propose an execution plan", Source: "builtin"},
		{Name: "compact", Description: "Summarize conversation history to free context window", Source: "builtin"},
		{Name: "clear", Description: "Clear current conversation context", Source: "builtin"},
		{Name: "review", Description: "Review current workspace changes and diff", Source: "builtin"},
		{Name: "diff", Description: "Inspect current git diff", Source: "builtin"},
		{Name: "model", Description: "Switch active model", Source: "builtin"},
		{Name: "help", Description: "Show available commands and shortcuts", Source: "builtin"},
		{Name: "undo", Description: "Undo the last turn or edit", Source: "builtin"},
	}
}

func ompUserSkillDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".omp", "agent", "skills"),
		filepath.Join(home, ".agents", "skills"),
	}
}

func classifyOMPCatalogError(ctx context.Context, err error, stderrTail string) error {
	if err == nil {
		return nil
	}
	var existing *adapter.CatalogError
	if errors.As(err, &existing) {
		return existing
	}
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return &adapter.CatalogError{Code: adapter.CatalogFailTimeout, Err: err}
	}
	if adapter.IsAuthErrorText(err.Error()) || adapter.IsAuthErrorText(stderrTail) {
		return &adapter.CatalogError{Code: adapter.CatalogFailAuthRequired, Err: err}
	}
	return &adapter.CatalogError{Code: adapter.CatalogFailFailed, Err: err}
}

func validateAccessMode(mode protocol.AccessMode) error {
	switch mode {
	case protocol.AccessAsk, protocol.AccessAutoEdit, protocol.AccessFullAuto, protocol.AccessPlan:
		return nil
	default:
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported access mode %q", mode),
			map[string]any{"access_mode": string(mode)},
		)
	}
}

func approvalFlagForMode(_ protocol.AccessMode) string {
	// Real `omp` only accepts `--approval-mode` values: always-ask, always-ask-cached, write, yolo.
	// Using `always-ask` for all modes routes every mutating tool request through the
	// `extension_ui_request` bridge so `evaluateAccessPolicy` enforces AccessAsk, AccessAutoEdit,
	// AccessFullAuto, and AccessPlan uniformly in-adapter without process restarts.
	return "always-ask"
}

func isValidOMPApprovalFlag(v string) bool {
	switch strings.TrimSpace(v) {
	case "always-ask", "always-ask-cached", "write", "yolo":
		return true
	default:
		return false
	}
}

func buildOMPRPCArgs(worktreePath string, mode protocol.AccessMode, resumeToken string) ([]string, error) {
	if err := validateAccessMode(mode); err != nil {
		return nil, err
	}
	args := []string{"--mode", "rpc"}
	if cwd := strings.TrimSpace(worktreePath); cwd != "" {
		args = append(args, "--cwd", cwd)
	}
	args = append(args, "--approval-mode", approvalFlagForMode(mode))
	if tok := strings.TrimSpace(resumeToken); tok != "" {
		args = append(args, "--resume", tok)
	}
	if err := validateOMPArgs(args); err != nil {
		return nil, err
	}
	return args, nil
}

func validateOMPArgs(args []string) error {
	for i := 0; i < len(args); i++ {
		trimmed := strings.TrimSpace(args[i])
		if trimmed == "--no-ui" || strings.HasPrefix(trimmed, "--no-ui=") {
			return protocol.NewRPCError(
				protocol.CodePolicyViolation,
				protocol.ErrInvalidParams,
				"omp invocation must never include --no-ui; approvals require the headless RPC UI bridge",
				map[string]any{"arg": trimmed},
			)
		}
		if trimmed == "--approval-mode" {
			val := ""
			if i+1 < len(args) {
				val = args[i+1]
				i++
			}
			if !isValidOMPApprovalFlag(val) {
				return protocol.NewRPCError(
					protocol.CodeInvalidParams,
					protocol.ErrInvalidParams,
					fmt.Sprintf("invalid omp --approval-mode value %q; expected one of always-ask, always-ask-cached, write, yolo", val),
					map[string]any{"approval_mode": val},
				)
			}
		} else if val, ok := strings.CutPrefix(trimmed, "--approval-mode="); ok {
			if !isValidOMPApprovalFlag(val) {
				return protocol.NewRPCError(
					protocol.CodeInvalidParams,
					protocol.ErrInvalidParams,
					fmt.Sprintf("invalid omp --approval-mode value %q; expected one of always-ask, always-ask-cached, write, yolo", val),
					map[string]any{"approval_mode": val},
				)
			}
		}
	}
	return nil
}

func ompFallbackDirs() []string {
	var dirs []string
	if runtime.GOOS == "windows" {
		if lad := os.Getenv("LOCALAPPDATA"); lad != "" {
			dirs = append(dirs, filepath.Join(lad, "Tern", "omp", "bin"))
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dirs = append(dirs,
				filepath.Join(home, ".local", "bin"),
				filepath.Join(home, ".omp", "bin"),
			)
		}
		return dirs
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".omp", "bin"),
		)
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	return dirs
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
