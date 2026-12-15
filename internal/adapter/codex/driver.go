package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultProbeTimeout            = 5 * time.Second
	defaultDiscoveryTimeout        = 20 * time.Second
	defaultCommandDiscoveryTimeout = 8 * time.Second
	maxModelListPages              = 100
)

// Driver probes local availability and spawns isolated Codex app-server sessions.
type Driver struct {
	binaryOverride string
}

var (
	_ adapter.Driver            = (*Driver)(nil)
	_ adapter.ModelDiscoverer   = (*Driver)(nil)
	_ adapter.CommandDiscoverer = (*Driver)(nil)
)

// NewDriver constructs an adapter.Driver for `codex app-server` (`protocol.HarnessCodex`).
func NewDriver(binaryOverride string) adapter.Driver {
	return &Driver{
		binaryOverride: strings.TrimSpace(binaryOverride),
	}
}

// StaticCapabilities returns the canonical Codex capability baseline (all 6 true).
func StaticCapabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}

// codexPeerShellEnvKeys lists the non-secret peer session metadata variables
// propagated to Codex's tool shell via `-c shell_environment_policy.set.<KEY>=<value>`.
// SKEIN_PEER_TOKEN is intentionally excluded so secrets never appear on CLI argv;
// `skeind peer` loads the scoped token from the 0600 SKEIN_PEER_CRED_FILE.
// PATH is intentionally NOT overwritten via shell_environment_policy.set so Codex
// inherits the subprocess PATH (already prepended with filepath.Dir(SKEIND_BIN) by
// adapter.BuildHeadlessEnv) while SKEIND_BIN is explicitly set for restricted policies.
var codexPeerShellEnvKeys = []string{
	"SKEIN_PEER_CRED_FILE",
	"SKEIN_PEER_ADDR",
	"SKEIN_SESSION_ID",
	"SKEIN_PROJECT_ID",
	"SKEIND_BIN",
	"SKEIN_BIN",
}

// AppServerArgs returns the exact CLI arguments for zero-telemetry stdio Codex app-server mode.
func AppServerArgs() []string {
	return []string{"app-server", "--listen", "stdio://", "-c", "analytics.enabled=false"}
}

// AppServerArgsForEnv returns AppServerArgs plus `-c shell_environment_policy.set.<KEY>=<quoted>`
// entries for non-secret peer metadata (including SKEIND_BIN) present in extraEnv so Codex tool
// shells receive them overlaid on top of the inherited default environment (including PATH from
// adapter.BuildHeadlessEnv) regardless of shell_environment_policy filtering.
func AppServerArgsForEnv(extraEnv map[string]string) []string {
	args := AppServerArgs()
	if len(extraEnv) == 0 {
		return args
	}
	for _, key := range codexPeerShellEnvKeys {
		val := strings.TrimSpace(extraEnv[key])
		if val == "" {
			continue
		}
		args = append(args, "-c", fmt.Sprintf("shell_environment_policy.set.%s=%s", key, strconv.Quote(val)))
	}
	return args
}

// AppServerArgsForSession returns AppServerArgsForEnv plus `-c mcp_servers.<name>.*`
// entries for every valid stdio MCP server in mcpServers. Server names and env keys are
// validated against [A-Za-z0-9_-] to prevent TOML key-path injection, and SKEIN_PEER_TOKEN
// is explicitly filtered so secrets never appear on CLI argv.
func AppServerArgsForSession(extraEnv map[string]string, mcpServers []adapter.MCPServerConfig) []string {
	args := AppServerArgsForEnv(extraEnv)
	mcpArgs, _ := buildCodexMCPServerArgs(mcpServers)
	return append(args, mcpArgs...)
}

func isValidCodexTOMLKeySegment(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isLetter && !isDigit && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func formatCodexTOMLStringArray(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(item))
	}
	b.WriteByte(']')
	return b.String()
}

func buildCodexMCPServerArgs(mcpServers []adapter.MCPServerConfig) (args []string, mounted []string) {
	if len(mcpServers) == 0 {
		return nil, nil
	}
	for _, srv := range mcpServers {
		name := srv.Name
		cmd := strings.TrimSpace(srv.Command)
		if !isValidCodexTOMLKeySegment(name) || cmd == "" {
			continue
		}
		args = append(args,
			"-c", fmt.Sprintf("mcp_servers.%s.command=%s", name, strconv.Quote(cmd)),
			"-c", fmt.Sprintf("mcp_servers.%s.args=%s", name, formatCodexTOMLStringArray(srv.Args)),
		)
		if len(srv.Env) > 0 {
			keys := make([]string, 0, len(srv.Env))
			for k := range srv.Env {
				if strings.EqualFold(strings.TrimSpace(k), "SKEIN_PEER_TOKEN") {
					continue
				}
				if !isValidCodexTOMLKeySegment(k) {
					continue
				}
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				args = append(args, "-c", fmt.Sprintf("mcp_servers.%s.env.%s=%s", name, k, strconv.Quote(srv.Env[k])))
			}
		}
		if !slices.Contains(mounted, name) {
			mounted = append(mounted, name)
		}
	}
	return args, mounted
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
// and performs the `initialize` -> `initialized` -> `thread/start` (or `thread/resume`) handshake.
func (d *Driver) StartSession(ctx context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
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
		Args:   AppServerArgsForSession(cfg.ExtraEnv, cfg.MCPServers),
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
	if err := sess.handshake(ctx, cfg.ResumeToken); err != nil {
		_ = sess.Close()
		return nil, err
	}
	return sess, nil
}

// DiscoveryTimeout returns the harness-appropriate timeout for dynamic Codex model discovery.
func (d *Driver) DiscoveryTimeout() time.Duration {
	return defaultDiscoveryTimeout
}

// ContextFingerprint returns a deterministic SHA-256 digest covering the resolved
// `codex` binary, `~/.codex/{auth.json,config.toml}` (honoring `CODEX_HOME`), and
// relevant environment variables (`CODEX_HOME`, `OPENAI_API_KEY`, `OPENAI_BASE_URL`).
func (d *Driver) ContextFingerprint(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	bin, _ := adapter.ResolveHarnessBinary(d.binaryOverride, "codex", codexFallbackDirs())
	return codexContextFingerprintForBin(bin), nil
}

func codexContextFingerprintForBin(bin string) string {
	codexHome := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	if codexHome == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			codexHome = filepath.Join(home, ".codex")
		}
	}
	var configPaths []string
	if codexHome != "" {
		configPaths = append(configPaths,
			filepath.Join(codexHome, "auth.json"),
			filepath.Join(codexHome, "config.toml"),
		)
	}
	envKeys := []string{"CODEX_HOME", "OPENAI_API_KEY", "OPENAI_BASE_URL"}
	return adapter.ComputeContextFingerprint(bin, configPaths, envKeys)
}

// DiscoverModels spawns `codex app-server --listen stdio:// -c analytics.enabled=false`,
// runs `initialize` + `initialized`, and paginates `model/list` to return live models.
func (d *Driver) DiscoverModels(ctx context.Context) (adapter.ModelDiscoveryResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.ModelDiscoveryResult{}, classifyCodexCatalogError(ctx, err, "")
	}

	discCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		discCtx, cancel = context.WithTimeout(ctx, d.DiscoveryTimeout())
		defer cancel()
	}

	bin, err := adapter.ResolveHarnessBinary(d.binaryOverride, "codex", codexFallbackDirs())
	if err != nil {
		return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
			Code: adapter.CatalogFailMissingExecutable,
			Err:  err,
		}
	}
	ctxHash := codexContextFingerprintForBin(bin)

	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: bin,
		Args:   AppServerArgs(),
		Env:    adapter.BuildHeadlessEnv(nil, nil),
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
			Err:  fmt.Errorf("failed to spawn codex app-server: %w", err),
		}
	}

	respCh := make(chan codexEnvelope, 16)
	readDone := make(chan struct{})
	var scanErr error
	go func() {
		defer close(readDone)
		scanner := bufio.NewScanner(proc.Stdout())
		scanner.Buffer(make([]byte, initialScannerBufSize), maxScannerBufSize)
		for scanner.Scan() {
			line := bytes.TrimSpace(scanner.Bytes())
			if len(line) == 0 {
				continue
			}
			var env codexEnvelope
			if json.Unmarshal(line, &env) != nil {
				continue
			}
			if hasNonNullID(env.ID) && env.Method == "" {
				select {
				case respCh <- env:
				case <-discCtx.Done():
					return
				}
			}
		}
		scanErr = scanner.Err()
	}()

	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer closeCancel()
		_ = proc.Close(closeCtx)
		<-readDone
	}()

	writeFrame := func(msg any) error {
		raw, mErr := json.Marshal(msg)
		if mErr != nil {
			return fmt.Errorf("codex marshal frame: %w", mErr)
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			return nil
		}
		frame := append(trimmed, '\n')
		_, wErr := proc.Stdin().Write(frame)
		return wErr
	}

	var nextID int64
	call := func(method string, params any) (json.RawMessage, error) {
		nextID++
		wantKey := fmt.Sprintf("n:%d", nextID)
		if err := writeFrame(codexClientRequest{
			ID:     nextID,
			Method: method,
			Params: params,
		}); err != nil {
			return nil, err
		}

		for {
			select {
			case env := <-respCh:
				if normalizeIDKey(env.ID) != wantKey {
					continue
				}
				if env.Error != nil {
					return nil, fmt.Errorf("codex %s failed (%d): %s", method, env.Error.Code, env.Error.Message)
				}
				return env.Result, nil

			case <-readDone:
				// Wait briefly for process exit/stderr flush.
				select {
				case <-proc.Done():
				case <-time.After(100 * time.Millisecond):
				}
				if scanErr != nil {
					return nil, fmt.Errorf("codex stdout read failed: %w", scanErr)
				}
				return nil, fmt.Errorf("codex app-server closed stdout during %s", method)

			case <-discCtx.Done():
				return nil, discCtx.Err()
			}
		}
	}

	initParams := initializeParams{
		ClientInfo: clientInfo{
			Name:    "skein",
			Title:   "Skein",
			Version: "0.1.0",
		},
		Capabilities: clientCapabilities{
			ExperimentalAPI: true,
		},
	}
	if _, err := call("initialize", initParams); err != nil {
		return adapter.ModelDiscoveryResult{}, classifyCodexCatalogError(discCtx, err, proc.StderrTail(stderrCrashTailBytes))
	}
	if err := writeFrame(codexClientNotification{Method: "initialized"}); err != nil {
		return adapter.ModelDiscoveryResult{}, classifyCodexCatalogError(discCtx, err, proc.StderrTail(stderrCrashTailBytes))
	}

	var allEntries []codexModelEntry
	seenCursors := make(map[string]struct{})
	cursor := ""
	for page := 0; page < maxModelListPages; page++ {
		raw, err := call("model/list", modelListParams{
			Limit:         100,
			Cursor:        cursor,
			IncludeHidden: false,
		})
		if err != nil {
			return adapter.ModelDiscoveryResult{}, classifyCodexCatalogError(discCtx, err, proc.StderrTail(stderrCrashTailBytes))
		}
		var res modelListResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return adapter.ModelDiscoveryResult{}, &adapter.CatalogError{
				Code: adapter.CatalogFailFailed,
				Err:  fmt.Errorf("codex model/list decode failed: %w", err),
			}
		}
		entries := res.Data
		if len(entries) == 0 && len(res.Models) > 0 {
			entries = res.Models
		}
		allEntries = append(allEntries, entries...)

		next := strings.TrimSpace(res.NextCursor)
		if next == "" {
			break
		}
		if _, dup := seenCursors[next]; dup {
			break
		}
		seenCursors[next] = struct{}{}
		cursor = next
	}

	return adapter.ModelDiscoveryResult{
		Models:      parseCodexModels(allEntries),
		ContextHash: ctxHash,
		FetchedAt:   time.Now().UTC(),
	}, nil
}

// DiscoverCommands spawns `codex app-server --listen stdio:// -c analytics.enabled=false`,
// runs `initialize` -> `initialized` -> `skills/list` (capped to ~8s), and merges
// returned skills with standard Codex built-in slash commands. On transient RPC failure
// or empty result, it falls back to scanning workspace and user Codex skill directories.
func (d *Driver) DiscoverCommands(ctx context.Context, cwd string) ([]protocol.SlashCommand, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	bin, err := adapter.ResolveHarnessBinary(d.binaryOverride, "codex", codexFallbackDirs())
	if err != nil {
		return nil, err
	}

	fallbackCommands := func() []protocol.SlashCommand {
		return adapter.MergeSlashCommands(
			codexBuiltinCommands(),
			adapter.ScanWorkspaceSkills(cwd, codexUserSkillDirs()...),
		)
	}

	discCtx, cancel := context.WithTimeout(ctx, defaultCommandDiscoveryTimeout)
	defer cancel()

	trimmedCwd := strings.TrimSpace(cwd)
	procDir := ""
	if trimmedCwd != "" {
		if info, statErr := os.Stat(trimmedCwd); statErr == nil && info.IsDir() {
			procDir = trimmedCwd
		}
	}

	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: bin,
		Args:   AppServerArgs(),
		Dir:    procDir,
		Env:    adapter.BuildHeadlessEnv(nil, nil),
	})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return fallbackCommands(), nil
	}

	respCh := make(chan codexEnvelope, 16)
	readDone := make(chan struct{})
	var scanErr error
	go func() {
		defer close(readDone)
		scanner := bufio.NewScanner(proc.Stdout())
		scanner.Buffer(make([]byte, initialScannerBufSize), maxScannerBufSize)
		for scanner.Scan() {
			line := bytes.TrimSpace(scanner.Bytes())
			if len(line) == 0 {
				continue
			}
			var env codexEnvelope
			if json.Unmarshal(line, &env) != nil {
				continue
			}
			if hasNonNullID(env.ID) && env.Method == "" {
				select {
				case respCh <- env:
				case <-discCtx.Done():
					return
				}
			}
		}
		scanErr = scanner.Err()
	}()

	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer closeCancel()
		_ = proc.Close(closeCtx)
		<-readDone
	}()

	writeFrame := func(msg any) error {
		raw, mErr := json.Marshal(msg)
		if mErr != nil {
			return fmt.Errorf("codex marshal frame: %w", mErr)
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			return nil
		}
		frame := append(trimmed, '\n')
		_, wErr := proc.Stdin().Write(frame)
		return wErr
	}

	var nextID int64
	call := func(method string, params any) (json.RawMessage, error) {
		nextID++
		wantKey := fmt.Sprintf("n:%d", nextID)
		if err := writeFrame(codexClientRequest{
			ID:     nextID,
			Method: method,
			Params: params,
		}); err != nil {
			return nil, err
		}

		for {
			select {
			case env := <-respCh:
				if normalizeIDKey(env.ID) != wantKey {
					continue
				}
				if env.Error != nil {
					return nil, fmt.Errorf("codex %s failed (%d): %s", method, env.Error.Code, env.Error.Message)
				}
				return env.Result, nil

			case <-readDone:
				select {
				case <-proc.Done():
				case <-time.After(100 * time.Millisecond):
				}
				if scanErr != nil {
					return nil, fmt.Errorf("codex stdout read failed: %w", scanErr)
				}
				return nil, fmt.Errorf("codex app-server closed stdout during %s", method)

			case <-discCtx.Done():
				return nil, discCtx.Err()
			}
		}
	}

	initParams := initializeParams{
		ClientInfo: clientInfo{
			Name:    "skein",
			Title:   "Skein",
			Version: "0.1.0",
		},
		Capabilities: clientCapabilities{
			ExperimentalAPI: true,
		},
	}
	if _, err := call("initialize", initParams); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return fallbackCommands(), nil
	}
	if err := writeFrame(codexClientNotification{Method: "initialized"}); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return fallbackCommands(), nil
	}

	var params skillsListParams
	if trimmedCwd != "" {
		params.Cwds = []string{trimmedCwd}
	}
	raw, err := call("skills/list", params)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return fallbackCommands(), nil
	}

	skills, err := parseCodexSkills(raw)
	if err != nil || len(skills) == 0 {
		return fallbackCommands(), nil
	}
	return adapter.MergeSlashCommands(codexBuiltinCommands(), skills), nil
}

func codexUserSkillDirs() []string {
	var dirs []string
	if codexHome := strings.TrimSpace(os.Getenv("CODEX_HOME")); codexHome != "" {
		dirs = append(dirs, filepath.Join(codexHome, "skills"))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".codex", "skills"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".agents", "skills"))
	}
	return dirs
}

func classifyCodexCatalogError(ctx context.Context, err error, stderrTail string) error {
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
