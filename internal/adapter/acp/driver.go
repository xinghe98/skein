// Package acp implements the unified Agent Client Protocol (ACP v1) harness
// adapter for OpenCode (`opencode acp`), Antigravity (`agy acp --stdio --disable-telemetry`),
// and Factory Droid (`droid exec --output-format acp --cwd <cwd>`).
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI package.
//   - Strict Antigravity compliance: every Antigravity spawn site obtains CLI arguments
//     from adapter.AntigravityACPArgs() and enforces adapter.ValidateAntigravityArgs(args)
//     before spawning; `-p` and `--print` are unconditionally blocked.
package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultProbeTimeout         = 3 * time.Second
	defaultHandshakeTimeout     = 15 * time.Second
	defaultCloseTimeout         = 4 * time.Second
	openCodeDiscoveryTimeout    = 25 * time.Second
	droidDiscoveryTimeout       = 25 * time.Second
	antigravityDiscoveryTimeout = 90 * time.Second
	defaultCommandWaitTimeout   = 1500 * time.Millisecond
	probeMaxOutputBytes         = 8 * 1024
	stderrDiagnosticBytes       = 4 * 1024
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

	droidProfile = harnessProfile{
		kind:        protocol.HarnessDroid,
		baseName:    "droid",
		displayName: "Droid",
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

// Driver implements adapter.Driver for an ACP v1 harness (OpenCode, Antigravity, or Droid).
type Driver struct {
	profile        harnessProfile
	binaryOverride string

	// Internal test hooks (unexported; accessible only within package acp tests).
	// Note: ValidateAntigravityArgs / ValidateAntigravityUsageArgs are ALWAYS enforced
	// unconditionally before any transport or subprocess is created, even when test hooks are configured.
	testArgsOverride      []string
	testProbeEnv          map[string]string
	testDiscoverEnv       map[string]string
	testSpawnAttempted    func(binary string, args []string)
	testTransportFactory  func(ctx context.Context, cfg adapter.SessionConfig, args []string) (sessionTransport, error)
	testQuotaRunner       func(ctx context.Context, bin string, args []string) ([]byte, string, error)
	testUsageArgsOverride []string
	testQuotaVersion      string
}

var (
	_ adapter.Driver            = (*Driver)(nil)
	_ adapter.ModelDiscoverer   = (*Driver)(nil)
	_ adapter.CommandDiscoverer = (*Driver)(nil)
)

func init() {
	adapter.RegisterDriverFactory(protocol.HarnessOpenCode, func(opts adapter.DriverBuildOptions) adapter.Driver {
		return NewOpenCodeDriver(opts.BinaryOverride)
	})
	adapter.RegisterDriverFactory(protocol.HarnessAntigravity, func(opts adapter.DriverBuildOptions) adapter.Driver {
		return NewAntigravityDriver(opts.BinaryOverride)
	})
	adapter.RegisterDriverFactory(protocol.HarnessDroid, func(opts adapter.DriverBuildOptions) adapter.Driver {
		return NewDroidDriver(opts.BinaryOverride)
	})
}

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

// NewDroidDriver constructs an ACP adapter.Driver for Factory Droid
// (`droid exec --output-format acp --cwd <cwd>`).
func NewDroidDriver(binaryOverride string) adapter.Driver {
	return &Driver{
		profile:        droidProfile,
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
		Capabilities: baselineCapabilitiesFor(d.profile.kind),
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
// ACP v1 handshake + session setup/resumption, and returns a live SessionHandle.
func (d *Driver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	if err := ctx.Err(); err != nil {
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

// DiscoveryTimeout returns the harness-appropriate timeout for dynamic ACP model discovery.
func (d *Driver) DiscoveryTimeout() time.Duration {
	switch d.profile.kind {
	case protocol.HarnessAntigravity:
		return antigravityDiscoveryTimeout
	case protocol.HarnessDroid:
		return droidDiscoveryTimeout
	default:
		return openCodeDiscoveryTimeout
	}
}

// ContextFingerprint returns a deterministic SHA-256 hash covering the resolved binary,
// harness config/auth files, and relevant environment variables.
func (d *Driver) ContextFingerprint(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	binPath, _ := adapter.ResolveHarnessBinary(d.binaryOverride, d.profile.baseName, fallbackDirsFor(d.profile.kind))
	return d.contextFingerprintForBin(binPath), nil
}

func (d *Driver) contextFingerprintForBin(binPath string) string {
	home, _ := os.UserHomeDir()
	appData := os.Getenv("APPDATA")
	localAppData := os.Getenv("LOCALAPPDATA")

	var configPaths []string
	var envKeys []string

	switch d.profile.kind {
	case protocol.HarnessOpenCode:
		if home != "" {
			configPaths = append(configPaths,
				filepath.Join(home, ".config", "opencode", "opencode.json"),
				filepath.Join(home, ".config", "opencode", "opencode.jsonc"),
				filepath.Join(home, ".local", "share", "opencode", "auth.json"),
			)
		}
		if xdgCfg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdgCfg != "" {
			configPaths = append(configPaths, filepath.Join(xdgCfg, "opencode", "opencode.json"))
		}
		if xdgData := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdgData != "" {
			configPaths = append(configPaths, filepath.Join(xdgData, "opencode", "auth.json"))
		}
		if ocCfg := strings.TrimSpace(os.Getenv("OPENCODE_CONFIG")); ocCfg != "" {
			configPaths = append(configPaths, ocCfg)
		}
		if runtime.GOOS == "windows" {
			if appData != "" {
				configPaths = append(configPaths, filepath.Join(appData, "opencode", "opencode.json"))
			}
			if localAppData != "" {
				configPaths = append(configPaths, filepath.Join(localAppData, "opencode", "auth.json"))
			}
		}
		envKeys = []string{
			"OPENCODE_CONFIG",
			"OPENCODE_CONFIG_CONTENT",
			"OPENCODE_API_KEY",
			"ANTHROPIC_API_KEY",
			"OPENAI_API_KEY",
			"GEMINI_API_KEY",
			"OPENROUTER_API_KEY",
			"XAI_API_KEY",
			"DEEPSEEK_API_KEY",
		}

	case protocol.HarnessAntigravity:
		if home != "" {
			configPaths = append(configPaths,
				filepath.Join(home, ".gemini", "settings.json"),
				filepath.Join(home, ".gemini", "oauth_creds.json"),
				filepath.Join(home, ".gemini", "google_accounts.json"),
				filepath.Join(home, ".config", "agy", "config.json"),
				filepath.Join(home, ".config", "agy", "auth.json"),
				filepath.Join(home, ".config", "antigravity", "config.json"),
			)
		}
		if runtime.GOOS == "windows" {
			if appData != "" {
				configPaths = append(configPaths, filepath.Join(appData, "agy", "config.json"))
			}
			if localAppData != "" {
				configPaths = append(configPaths, filepath.Join(localAppData, "agy", "config.json"))
			}
		}
		envKeys = []string{
			"GEMINI_API_KEY",
			"GOOGLE_API_KEY",
			"GOOGLE_APPLICATION_CREDENTIALS",
			"AGY_CONFIG",
			"AGY_HOME",
			"ANTHROPIC_API_KEY",
			"OPENAI_API_KEY",
		}

	case protocol.HarnessDroid:
		// Intentionally omit ~/.factory/org-managed-settings.cache.json because
		// `droid exec` refreshes its mtime on startup, which would otherwise
		// trigger ModelCatalogManager's mid-discovery context-race retry loop.
		if home != "" {
			configPaths = append(configPaths,
				filepath.Join(home, ".factory", "settings.json"),
				filepath.Join(home, ".factory", "auth.v2.keyring"),
				filepath.Join(home, ".factory", "host.json"),
			)
		}
		if xdgCfg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdgCfg != "" {
			configPaths = append(configPaths, filepath.Join(xdgCfg, "factory", "settings.json"))
		}
		if factoryHome := strings.TrimSpace(os.Getenv("FACTORY_HOME")); factoryHome != "" {
			configPaths = append(configPaths, filepath.Join(factoryHome, "settings.json"))
		}
		envKeys = []string{
			"FACTORY_API_KEY",
			"FACTORY_HOME",
			"ANTHROPIC_API_KEY",
			"OPENAI_API_KEY",
			"GEMINI_API_KEY",
			"XAI_API_KEY",
			"DEEPSEEK_API_KEY",
			"OPENROUTER_API_KEY",
		}
	}

	return adapter.ComputeContextFingerprint(binPath, configPaths, envKeys)
}

// DiscoverModels queries the real upstream ACP harness (`opencode acp` or
// `agy acp --stdio --disable-telemetry`) using raw JSON-RPC requests so BOTH
// `configOptions` AND legacy `models.availableModels` are preserved.
func (d *Driver) DiscoverModels(ctx context.Context) (adapter.ModelDiscoveryResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.ModelDiscoveryResult{}, classifyACPCatalogError(ctx, err, "")
	}

	discCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		discCtx, cancel = context.WithTimeout(ctx, d.DiscoveryTimeout())
		defer cancel()
	}

	cwd, err := resolveSessionCwd("")
	if err != nil {
		cwd = os.TempDir()
	}

	// Enforces Antigravity compliance gate (#1) before any binary resolution or spawn!
	args, err := d.buildSessionArgs(cwd)
	if err != nil {
		return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
			Code: adapter.CatalogFailFailed,
			Err:  err,
		}
	}

	var (
		transport sessionTransport
		binPath   string
	)
	if d.testTransportFactory != nil {
		if d.testSpawnAttempted != nil {
			d.testSpawnAttempted("in-memory-pipe", slices.Clone(args))
		}
		transport, err = d.testTransportFactory(discCtx, adapter.SessionConfig{WorktreePath: cwd}, slices.Clone(args))
		if err != nil {
			return adapter.ModelDiscoveryResult{}, classifyACPCatalogError(discCtx, err, "")
		}
	} else {
		// Re-enforce Antigravity compliance gate (#2) prior to binary resolution & spawn.
		if d.profile.kind == protocol.HarnessAntigravity {
			if err := adapter.ValidateAntigravityArgs(args); err != nil {
				return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
					Code: adapter.CatalogFailFailed,
					Err:  err,
				}
			}
		}

		binPath, err = adapter.ResolveHarnessBinary(d.binaryOverride, d.profile.baseName, fallbackDirsFor(d.profile.kind))
		if err != nil {
			return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
				Code: adapter.CatalogFailMissingExecutable,
				Err:  err,
			}
		}

		transport, err = d.spawnSubprocessTransport(adapter.SessionConfig{
			WorktreePath: cwd,
			ExtraEnv:     d.testDiscoverEnv,
		}, cwd, args)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
				return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
					Code: adapter.CatalogFailMissingExecutable,
					Err:  err,
				}
			}
			return adapter.ModelDiscoveryResult{}, classifyACPCatalogError(discCtx, err, "")
		}
	}

	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer closeCancel()
		_ = transport.Close(closeCtx)
	}()

	ctxHash := d.contextFingerprintForBin(binPath)

	conn := acp.NewConnection(nil, transport.Stdin(), transport.Stdout())
	conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))

	initResp, err := acp.SendRequest[acpRawInitResponse](conn, discCtx, "initialize", acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo: &acp.Implementation{
			Name:    "skein",
			Title:   acp.Ptr("Skein"),
			Version: "0.1.0",
		},
		ClientCapabilities: acp.ClientCapabilities{
			Fs:       acp.FileSystemCapabilities{ReadTextFile: false, WriteTextFile: false},
			Terminal: false,
		},
	})
	if err != nil {
		return adapter.ModelDiscoveryResult{}, classifyACPCatalogError(discCtx, err, transport.StderrTail(stderrDiagnosticBytes))
	}

	if acpMetaSupportsFactoryModelsList(initResp.AgentCapabilities.Meta) {
		rawFactory, facErr := acp.SendRequest[json.RawMessage](conn, discCtx, "_factory/models/list", map[string]any{})
		if facErr == nil {
			models := extractFactoryModelsList(rawFactory, readFactoryDefaultModelID())
			return adapter.ModelDiscoveryResult{
				Models:      models,
				ContextHash: ctxHash,
				FetchedAt:   time.Now().UTC(),
			}, nil
		}
		var reqErr *acp.RequestError
		if !errors.As(facErr, &reqErr) || reqErr.Code != protocol.CodeMethodNotFound {
			return adapter.ModelDiscoveryResult{}, classifyACPCatalogError(discCtx, facErr, transport.StderrTail(stderrDiagnosticBytes))
		}
	}

	var rawResp acpRawSessionResponse
	usedOptions := false
	if initResp.AgentCapabilities.SessionCapabilities.Options != nil {
		resp, optErr := acp.SendRequest[acpRawSessionResponse](conn, discCtx, "session/options", map[string]any{
			"cwd": cwd,
		})
		if optErr == nil {
			rawResp = resp
			usedOptions = true
		} else {
			var reqErr *acp.RequestError
			if !errors.As(optErr, &reqErr) || reqErr.Code != protocol.CodeMethodNotFound {
				return adapter.ModelDiscoveryResult{}, classifyACPCatalogError(discCtx, optErr, transport.StderrTail(stderrDiagnosticBytes))
			}
		}
	}

	if !usedOptions {
		resp, newErr := acp.SendRequest[acpRawSessionResponse](conn, discCtx, "session/new", map[string]any{
			"cwd":        cwd,
			"mcpServers": []any{},
		})
		if newErr != nil {
			return adapter.ModelDiscoveryResult{}, classifyACPCatalogError(discCtx, newErr, transport.StderrTail(stderrDiagnosticBytes))
		}
		rawResp = resp

		if initResp.AgentCapabilities.SessionCapabilities.Close != nil && strings.TrimSpace(string(rawResp.SessionId)) != "" {
			closeSessCtx, closeSessCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			_, _ = acp.SendRequest[json.RawMessage](conn, closeSessCtx, "session/close", map[string]any{
				"sessionId": string(rawResp.SessionId),
			})
			closeSessCancel()
		}
	}

	extracted := extractACPModels(parseRawConfigOptions(rawResp.ConfigOptions), rawResp.Models, d.profile)
	return adapter.ModelDiscoveryResult{
		Models:      extracted.Models,
		ContextHash: ctxHash,
		FetchedAt:   time.Now().UTC(),
	}, nil
}

// DiscoverCommands spawns the ACP harness (`opencode acp --cwd <cwd>` or
// `agy acp --stdio --disable-telemetry`), initializes a short-lived session,
// captures `session/update` `available_commands_update` notifications, sends
// best-effort `session/close`, and returns normalized deduplicated slash commands.
func (d *Driver) DiscoverCommands(ctx context.Context, cwd string) ([]protocol.SlashCommand, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	discCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		discCtx, cancel = context.WithTimeout(ctx, d.DiscoveryTimeout())
		defer cancel()
	}

	resolvedCwd, err := resolveSessionCwd(cwd)
	if err != nil {
		resolvedCwd = os.TempDir()
	}

	// Enforces Antigravity compliance gate (#1) before any binary resolution or spawn.
	args, err := d.buildSessionArgs(resolvedCwd)
	if err != nil {
		return nil, err
	}

	var transport sessionTransport
	if d.testTransportFactory != nil {
		if d.testSpawnAttempted != nil {
			d.testSpawnAttempted("in-memory-pipe", slices.Clone(args))
		}
		transport, err = d.testTransportFactory(discCtx, adapter.SessionConfig{WorktreePath: resolvedCwd}, slices.Clone(args))
		if err != nil {
			return nil, convertACPErrorForHarness(d.profile.kind, "ACP command discovery failed", err, "")
		}
	} else {
		// Re-enforce Antigravity compliance gate (#2) prior to binary resolution & spawn.
		if d.profile.kind == protocol.HarnessAntigravity {
			if err := adapter.ValidateAntigravityArgs(args); err != nil {
				return nil, err
			}
		}
		transport, err = d.spawnSubprocessTransport(adapter.SessionConfig{
			WorktreePath: resolvedCwd,
			ExtraEnv:     d.testDiscoverEnv,
		}, resolvedCwd, args)
		if err != nil {
			return nil, err
		}
	}

	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer closeCancel()
		_ = transport.Close(closeCtx)
	}()

	var (
		cmdMu        sync.Mutex
		capturedCmds []protocol.SlashCommand
		gotCmdsOnce  sync.Once
		gotCmdsCh    = make(chan struct{})
	)
	handler := func(_ context.Context, method string, params json.RawMessage) (any, *acp.RequestError) {
		if method != "session/update" {
			return nil, nil
		}
		cmds, ok := parseAvailableCommandsNotification(params)
		if !ok {
			return nil, nil
		}
		cmdMu.Lock()
		capturedCmds = cmds
		cmdMu.Unlock()
		if len(cmds) > 0 {
			gotCmdsOnce.Do(func() { close(gotCmdsCh) })
		}
		return nil, nil
	}

	conn := acp.NewConnection(handler, transport.Stdin(), transport.Stdout())
	conn.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))

	initResp, err := acp.SendRequest[acpRawInitResponse](conn, discCtx, "initialize", acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo: &acp.Implementation{
			Name:    "skein",
			Title:   acp.Ptr("Skein"),
			Version: "0.1.0",
		},
		ClientCapabilities: acp.ClientCapabilities{
			Fs:       acp.FileSystemCapabilities{ReadTextFile: false, WriteTextFile: false},
			Terminal: false,
		},
	})
	if err != nil {
		return nil, convertACPErrorForHarness(d.profile.kind, "ACP command discovery initialize failed", err, transport.StderrTail(stderrDiagnosticBytes))
	}

	rawResp, err := acp.SendRequest[acpRawSessionResponse](conn, discCtx, "session/new", map[string]any{
		"cwd":        resolvedCwd,
		"mcpServers": []any{},
	})
	if err != nil {
		return nil, convertACPErrorForHarness(d.profile.kind, "ACP command discovery session/new failed", err, transport.StderrTail(stderrDiagnosticBytes))
	}

	waitTimer := time.NewTimer(defaultCommandWaitTimeout)
	select {
	case <-gotCmdsCh:
	case <-waitTimer.C:
	case <-conn.Done():
	case <-discCtx.Done():
	}
	waitTimer.Stop()

	if initResp.AgentCapabilities.SessionCapabilities.Close != nil && strings.TrimSpace(string(rawResp.SessionId)) != "" {
		closeSessCtx, closeSessCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_, _ = acp.SendRequest[json.RawMessage](conn, closeSessCtx, "session/close", map[string]any{
			"sessionId": string(rawResp.SessionId),
		})
		closeSessCancel()
	}

	cmdMu.Lock()
	result := adapter.MergeSlashCommands(capturedCmds)
	cmdMu.Unlock()

	if len(result) == 0 && discCtx.Err() != nil {
		return nil, discCtx.Err()
	}
	return result, nil
}

func classifyACPCatalogError(ctx context.Context, err error, stderrTail string) error {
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
	var reqErr *acp.RequestError
	if errors.As(err, &reqErr) {
		if reqErr.Code == -32000 || adapter.IsAuthErrorText(reqErr.Message) || adapter.IsAuthErrorText(string(reqErr.Data)) {
			return &adapter.CatalogError{Code: adapter.CatalogFailAuthRequired, Err: err}
		}
	}
	if adapter.IsAuthErrorText(err.Error()) || adapter.IsAuthErrorText(stderrTail) {
		return &adapter.CatalogError{Code: adapter.CatalogFailAuthRequired, Err: err}
	}
	return &adapter.CatalogError{Code: adapter.CatalogFailFailed, Err: fmt.Errorf("ACP model discovery failed: %w", err)}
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
	case protocol.HarnessDroid:
		args = []string{"exec", "--output-format", "acp", "--cwd", cwd}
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
			map[string]any{
				"binary":  binPath,
				"harness": string(d.profile.kind),
				"reason":  compactACPReason("failed to spawn ACP harness subprocess", err, ""),
			},
		)
	}
	return proc, nil
}

func baselineCapabilities() protocol.Capabilities {
	return baselineCapabilitiesFor("")
}

func baselineCapabilitiesFor(kind protocol.HarnessKind) protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            kind == protocol.HarnessAntigravity || kind == protocol.HarnessDroid,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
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
	case protocol.HarnessDroid:
		if home != "" {
			add(filepath.Join(home, "bin"))
			add(filepath.Join(home, ".local", "bin"))
			add(filepath.Join(home, ".factory", "bin"))
		}
		if runtime.GOOS == "windows" {
			if localAppData != "" {
				add(filepath.Join(localAppData, "factory", "bin"))
			}
			if appData != "" {
				add(filepath.Join(appData, "npm"))
			}
		} else {
			add("/opt/homebrew/bin")
			add("/usr/local/bin")
		}
	}
	return dirs
}
