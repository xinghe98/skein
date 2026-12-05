package omp

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const defaultProbeTimeout = 5 * time.Second

// Driver implements adapter.Driver for OMP (`omp --mode rpc`).
type Driver struct {
	binaryOverride string
}

var (
	_ adapter.Driver             = (*Driver)(nil)
	_ adapter.SessionForkStarter = (*Driver)(nil)
)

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
		Models:       defaultOMPModels(),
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
	if err := cfg.ValidateTokens(); err != nil {
		return nil, err
	}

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
	if err := h.spawnAndHandshake(ctx, mode, cfg.ResumeToken, cfg.ForkSourceToken); err != nil {
		return nil, err
	}
	return h, nil
}

// StartForkedSession validates ForkSourceToken and spawns an isolated `omp --mode rpc`
// subprocess that resumes the source session and atomically forks it during handshake.
func (d *Driver) StartForkedSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateForkConfig(); err != nil {
		return nil, err
	}
	return d.StartSession(ctx, cfg)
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

func defaultOMPModels() []protocol.ModelInfo {
	return []protocol.ModelInfo{
		{
			ID:              "anthropic/claude-opus-4-6",
			DisplayName:     "Claude Opus 4.6",
			Provider:        "Anthropic",
			ReasoningEffort: "high",
			Efforts:         []string{"off", "low", "medium", "high", "max"},
			Default:         true,
		},
		{
			ID:              "anthropic/claude-sonnet-4-5",
			DisplayName:     "Claude Sonnet 4.5",
			Provider:        "Anthropic",
			ReasoningEffort: "medium",
			Efforts:         []string{"off", "low", "medium", "high"},
		},
		{
			ID:              "openai/gpt-5.3-codex",
			DisplayName:     "GPT-5.3 Codex",
			Provider:        "OpenAI",
			ReasoningEffort: "high",
			Efforts:         []string{"low", "medium", "high", "xhigh"},
		},
		{
			ID:              "google/gemini-3-pro",
			DisplayName:     "Gemini 3 Pro",
			Provider:        "Google",
			ReasoningEffort: "medium",
			Efforts:         []string{"low", "medium", "high"},
		},
	}
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
