package codex

import (
	"context"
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

// Driver probes local availability and spawns isolated Codex app-server sessions.
type Driver struct {
	binaryOverride string
}

var (
	_ adapter.Driver             = (*Driver)(nil)
	_ adapter.SessionForkStarter = (*Driver)(nil)
)

// NewDriver constructs an adapter.Driver for `codex app-server` (`protocol.HarnessCodex`).
func NewDriver(binaryOverride string) adapter.Driver {
	return &Driver{
		binaryOverride: strings.TrimSpace(binaryOverride),
	}
}

// StaticCapabilities returns the canonical Codex capability baseline (all 7 true).
func StaticCapabilities() protocol.Capabilities {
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

// AppServerArgs returns the exact CLI arguments for zero-telemetry stdio Codex app-server mode.
func AppServerArgs() []string {
	return []string{"app-server", "--listen", "stdio://", "-c", "analytics.enabled=false"}
}

// Kind returns protocol.HarnessCodex.
func (d *Driver) Kind() protocol.HarnessKind {
	return protocol.HarnessCodex
}

// Probe checks whether `codex` is installed and executable, running `<bin> --version`.
// If `codex` is not installed, Probe returns Available: false without an error.
func (d *Driver) Probe(ctx context.Context) (protocol.HarnessInfo, error) {
	info := protocol.HarnessInfo{
		Kind:         protocol.HarnessCodex,
		DisplayName:  "Codex CLI",
		Available:    false,
		Capabilities: StaticCapabilities(),
		Models:       defaultCodexModels(),
	}

	bin, err := adapter.ResolveHarnessBinary(d.binaryOverride, "codex", codexFallbackDirs())
	if err != nil {
		return info, nil
	}
	info.BinaryPath = bin

	probeCtx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()

	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: bin,
		Args:   []string{"--version"},
		Env:    adapter.BuildHeadlessEnv(nil, nil),
	})
	if err != nil {
		return info, nil
	}

	type readResult struct {
		data []byte
		err  error
	}
	readCh := make(chan readResult, 1)
	go func() {
		b, rErr := io.ReadAll(io.LimitReader(proc.Stdout(), 8192))
		readCh <- readResult{data: b, err: rErr}
	}()

	var out []byte
	select {
	case res := <-readCh:
		out = res.data
	case <-probeCtx.Done():
		_ = proc.Close(context.Background())
		if ctx.Err() != nil {
			return info, ctx.Err()
		}
		return info, nil
	}

	select {
	case <-proc.Done():
	case <-probeCtx.Done():
		_ = proc.Close(context.Background())
		if ctx.Err() != nil {
			return info, ctx.Err()
		}
		return info, nil
	}

	waitErr := proc.WaitErr()
	_ = proc.Close(context.Background())
	if waitErr != nil {
		return info, nil
	}

	rawVer := strings.TrimSpace(string(out))
	if rawVer == "" {
		rawVer = proc.StderrTail(256)
	}
	info.Available = true
	info.Version = parseCodexVersion(rawVer)
	return info, nil
}

// StartSession spawns `codex app-server --listen stdio:// -c analytics.enabled=false`
// and performs the `initialize` -> `initialized` -> `thread/start` (or `thread/resume` / `thread/fork`) handshake.
func (d *Driver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateTokens(); err != nil {
		return nil, err
	}

	override := strings.TrimSpace(cfg.BinaryOverride)
	if override == "" {
		override = d.binaryOverride
	}

	bin, err := adapter.ResolveHarnessBinary(override, "codex", codexFallbackDirs())
	if err != nil {
		return nil, err
	}

	mode := cfg.AccessMode
	if mode == "" {
		mode = protocol.AccessAsk
	}
	approvalPolicy, sandbox, err := mapAccessMode(mode)
	if err != nil {
		return nil, err
	}

	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: bin,
		Args:   AppServerArgs(),
		Dir:    cfg.WorktreePath,
		Env:    adapter.BuildHeadlessEnv(nil, cfg.ExtraEnv),
	})
	if err != nil {
		return nil, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			"failed to spawn codex app-server: "+err.Error(),
			map[string]any{"binary": bin},
		)
	}

	sess := newSession(proc, cfg, mode, approvalPolicy, sandbox)
	if err := sess.handshake(ctx, cfg.ResumeToken, cfg.ForkSourceToken); err != nil {
		_ = sess.Close()
		return nil, err
	}
	return sess, nil
}

// StartForkedSession validates cfg.ForkSourceToken and spawns a fresh `codex app-server`
// session atomically forked from that upstream thread via `thread/fork`.
func (d *Driver) StartForkedSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := cfg.ValidateForkConfig(); err != nil {
		return nil, err
	}
	return d.StartSession(ctx, cfg)
}

func defaultCodexModels() []protocol.ModelInfo {
	return []protocol.ModelInfo{
		{
			ID:              "gpt-5.3-codex",
			DisplayName:     "GPT-5.3 Codex",
			Provider:        "OpenAI",
			ReasoningEffort: "high",
			Efforts:         []string{"low", "medium", "high", "xhigh"},
			Default:         true,
		},
		{
			ID:              "gpt-5.2-codex",
			DisplayName:     "GPT-5.2 Codex",
			Provider:        "OpenAI",
			ReasoningEffort: "medium",
			Efforts:         []string{"low", "medium", "high", "xhigh"},
		},
		{
			ID:              "gpt-5",
			DisplayName:     "GPT-5",
			Provider:        "OpenAI",
			ReasoningEffort: "medium",
			Efforts:         []string{"minimal", "low", "medium", "high"},
		},
		{
			ID:              "o4-mini",
			DisplayName:     "o4-mini",
			Provider:        "OpenAI",
			ReasoningEffort: "medium",
			Efforts:         []string{"low", "medium", "high"},
		},
	}
}

func parseCodexVersion(raw string) string {
	line := strings.TrimSpace(raw)
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	lower := strings.ToLower(line)
	if strings.HasPrefix(lower, "codex-cli ") {
		return strings.TrimSpace(line[len("codex-cli "):])
	}
	if strings.HasPrefix(lower, "codex ") {
		return strings.TrimSpace(line[len("codex "):])
	}
	return line
}

func codexFallbackDirs() []string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		var dirs []string
		if appData := os.Getenv("APPDATA"); appData != "" {
			dirs = append(dirs, filepath.Join(appData, "npm"))
		}
		if home != "" {
			dirs = append(dirs,
				filepath.Join(home, "AppData", "Roaming", "npm"),
				filepath.Join(home, "scoop", "apps", "nodejs-lts", "current", "bin"),
				filepath.Join(home, "scoop", "apps", "nodejs", "current", "bin"),
				filepath.Join(home, "scoop", "shims"),
			)
		}
		return dirs
	}
	var dirs []string
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, ".local", "bin"),
		)
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	return dirs
}
