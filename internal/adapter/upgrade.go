package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultRegistryCheckTimeout = 8 * time.Second
	maxRegistryResponseBytes    = 64 * 1024
)

// npmRegistryBaseURL is overridable in tests so registry checks never hit the network during unit tests.
var npmRegistryBaseURL = "https://registry.npmjs.org"

// npmRegistryHTTPClient is overridable in tests.
var npmRegistryHTTPClient = &http.Client{Timeout: defaultRegistryCheckTimeout}

// FormatCommandPreview renders a concise human-readable command preview for UI metadata.
func FormatCommandPreview(binary string, args []string) string {
	base := strings.TrimSpace(binary)
	if base != "" {
		// Use base name for standard executables while keeping full path only if ambiguous.
		b := filepath.Base(base)
		ext := strings.ToLower(filepath.Ext(b))
		if ext == ".exe" || ext == ".cmd" || ext == ".bat" {
			b = strings.TrimSuffix(b, filepath.Ext(b))
		}
		if b != "" && b != "." && b != "/" {
			base = b
		}
	}
	parts := make([]string, 0, 1+len(args))
	if base != "" {
		parts = append(parts, base)
	}
	for _, a := range args {
		t := strings.TrimSpace(a)
		if t == "" {
			continue
		}
		if strings.ContainsAny(t, " \t") {
			parts = append(parts, `"`+t+`"`)
		} else {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// BuildCustomUpgradePlan constructs a HarnessUpgradePlan from a user-configured command slice.
// For Antigravity, `-p`/`--print`/`--prompt` is still strictly blocked.
func BuildCustomUpgradePlan(kind protocol.HarnessKind, customCommand []string) (HarnessUpgradePlan, error) {
	if len(customCommand) == 0 {
		return HarnessUpgradePlan{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"custom upgrade command must not be empty",
			map[string]any{"harness": string(kind)},
		)
	}
	bin := strings.TrimSpace(customCommand[0])
	if bin == "" {
		return HarnessUpgradePlan{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"custom upgrade executable must not be empty",
			map[string]any{"harness": string(kind)},
		)
	}
	args := make([]string, 0, len(customCommand)-1)
	for _, a := range customCommand[1:] {
		if t := strings.TrimSpace(a); t != "" {
			args = append(args, t)
		}
	}
	if kind == protocol.HarnessAntigravity {
		if err := ValidateAntigravityUpdateArgs(args, true); err != nil {
			return HarnessUpgradePlan{}, err
		}
	}
	resolved, err := ResolveHarnessBinary("", bin, nil)
	if err != nil {
		// If the user passed a bare command name already resolvable via LookPath, fallback cleanly.
		if lp, lpErr := exec.LookPath(bin); lpErr == nil {
			resolved = lp
		} else {
			resolved = bin
		}
	}
	return HarnessUpgradePlan{
		SupportsCheck:   false,
		SupportsUpgrade: true,
		Method:          "custom",
		CommandPreview:  FormatCommandPreview(bin, args),
		UpgradeBinary:   resolved,
		UpgradeArgs:     args,
	}, nil
}

// FetchNPMRegistryLatestVersion queries the npm registry `/<pkg>/latest` endpoint with
// strict timeout and response-size caps, returning the latest published semver string.
func FetchNPMRegistryLatestVersion(ctx context.Context, pkgName string) (string, error) {
	pkg := strings.TrimSpace(pkgName)
	if pkg == "" {
		return "", fmt.Errorf("npm package name is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	checkCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		checkCtx, cancel = context.WithTimeout(ctx, defaultRegistryCheckTimeout)
		defer cancel()
	}

	base := strings.TrimRight(strings.TrimSpace(npmRegistryBaseURL), "/")
	// Escape scoped package names safely while keeping "@scope/pkg" form expected by npm registry.
	escapedPkg := pkg
	if strings.HasPrefix(pkg, "@") {
		if slash := strings.IndexByte(pkg, '/'); slash > 0 {
			escapedPkg = "@" + url.PathEscape(pkg[1:slash]) + "/" + url.PathEscape(pkg[slash+1:])
		}
	} else {
		escapedPkg = url.PathEscape(pkg)
	}
	endpoint := base + "/" + escapedPkg + "/latest"

	req, err := http.NewRequestWithContext(checkCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "skein-harness-check")

	resp, err := npmRegistryHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("npm registry returned HTTP %d for %s", resp.StatusCode, pkg)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRegistryResponseBytes))
	if err != nil {
		return "", err
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("failed to parse npm registry metadata for %s: %w", pkg, err)
	}
	ver := strings.TrimSpace(payload.Version)
	if ver == "" {
		return "", fmt.Errorf("npm registry returned empty version for %s", pkg)
	}
	return ver, nil
}

// EvaluateRegistryUpdateCheck compares currentVersion against latestVersion from a package registry.
func EvaluateRegistryUpdateCheck(currentVersion, latestVersion string) HarnessUpdateCheckResult {
	latest := strings.TrimSpace(latestVersion)
	if latest == "" {
		return HarnessUpdateCheckResult{
			Status: protocol.HarnessUpdateCheckError,
		}
	}
	if strings.TrimSpace(currentVersion) != "" && protocol.CompareHarnessVersions(latest, currentVersion) > 0 {
		return HarnessUpdateCheckResult{
			Status:        protocol.HarnessUpdateCheckAvailable,
			LatestVersion: latest,
		}
	}
	return HarnessUpdateCheckResult{
		Status:        protocol.HarnessUpdateCheckUpToDate,
		LatestVersion: latest,
	}
}

var (
	reUpdateAvailableVer = regexp.MustCompile(`(?i)(?:update\s+available|new\s+version(?:\s+available)?|available\s+version|latest(?:\s+version)?)\s*[:\-]\s*v?(\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?)`)
	reArrowVersion       = regexp.MustCompile(`v?\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?\s*(?:->|→)\s*v?(\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?)`)
)

// ParseCLIUpdateCheckOutput interprets output from `<harness> update --check` (e.g. Droid, OMP),
// handling externally-managed installations (such as Tern-managed OMP), update-available banners,
// and up-to-date messages cleanly.
func ParseCLIUpdateCheckOutput(currentVersion, rawOutput string) HarnessUpdateCheckResult {
	cleaned := strings.TrimSpace(protocol.StripANSIEscapes(rawOutput))
	lower := strings.ToLower(cleaned)

	// Detect externally managed installations (e.g. "kept up to date by Tern; update it from Tern.")
	if strings.Contains(lower, "kept up to date by") ||
		strings.Contains(lower, "managed by ") ||
		strings.Contains(lower, "update it from ") {
		firstLine := firstNonEmptyLine(cleaned)
		return HarnessUpdateCheckResult{
			Status:     protocol.HarnessUpdateCheckUnsupported,
			Message:    firstLine,
			OutputTail: cleaned,
		}
	}

	if m := reUpdateAvailableVer.FindStringSubmatch(cleaned); len(m) >= 2 {
		latest := strings.TrimSpace(m[1])
		res := EvaluateRegistryUpdateCheck(currentVersion, latest)
		res.OutputTail = cleaned
		return res
	}
	if m := reArrowVersion.FindStringSubmatch(cleaned); len(m) >= 2 {
		latest := strings.TrimSpace(m[1])
		res := EvaluateRegistryUpdateCheck(currentVersion, latest)
		res.OutputTail = cleaned
		return res
	}

	if strings.Contains(lower, "up to date") ||
		strings.Contains(lower, "up-to-date") ||
		strings.Contains(lower, "latest version") ||
		strings.Contains(lower, "no updates available") ||
		strings.Contains(lower, "already on the latest") {
		return HarnessUpdateCheckResult{
			Status:        protocol.HarnessUpdateCheckUpToDate,
			LatestVersion: protocol.NormalizeHarnessVersion(currentVersion),
			OutputTail:    cleaned,
		}
	}

	if strings.Contains(lower, "update available") {
		return HarnessUpdateCheckResult{
			Status:     protocol.HarnessUpdateCheckAvailable,
			OutputTail: cleaned,
		}
	}

	return HarnessUpdateCheckResult{
		Status:     protocol.HarnessUpdateCheckUnknown,
		Message:    firstNonEmptyLine(cleaned),
		OutputTail: cleaned,
	}
}

func firstNonEmptyLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// RunHeadlessCheckCommand runs a bounded, non-interactive check command (like `droid update --check`)
// and returns the combined stripped stdout+stderr output along with any execution error.
func RunHeadlessCheckCommand(ctx context.Context, bin string, args []string, extraEnv map[string]string, stripEnvKeys []string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	checkCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		checkCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	env := BuildHeadlessEnv(extraEnv, nil)
	if len(stripEnvKeys) > 0 {
		env = FilterEnvKeys(env, stripEnvKeys)
	}

	proc, err := StartProcess(ProcessSpec{
		Binary: bin,
		Args:   args,
		Env:    env,
	})
	if err != nil {
		return "", err
	}
	_ = proc.Stdin().Close()

	type readRes struct {
		data []byte
		err  error
	}
	ch := make(chan readRes, 1)
	go func() {
		b, rErr := io.ReadAll(io.LimitReader(proc.Stdout(), 64*1024))
		ch <- readRes{data: b, err: rErr}
	}()

	var stdoutBytes []byte
	select {
	case <-checkCtx.Done():
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = proc.Close(closeCtx)
		closeCancel()
		<-ch
		return proc.StderrTail(4096), checkCtx.Err()
	case res := <-ch:
		stdoutBytes = res.data
	}

	exitErr := proc.WaitErr()
	stderrTail := proc.StderrTail(4096)
	combined := strings.TrimSpace(string(stdoutBytes))
	if stderrTail != "" {
		if combined != "" {
			combined += "\n" + stderrTail
		} else {
			combined = stderrTail
		}
	}
	return combined, exitErr
}

// FilterEnvKeys removes matching environment variable keys (case-insensitive on Windows) from env.
func FilterEnvKeys(env []string, stripKeys []string) []string {
	if len(stripKeys) == 0 || len(env) == 0 {
		return env
	}
	drop := make(map[string]struct{}, len(stripKeys))
	for _, k := range stripKeys {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" {
			continue
		}
		if runtime.GOOS == "windows" {
			drop[strings.ToUpper(trimmed)] = struct{}{}
		} else {
			drop[trimmed] = struct{}{}
		}
	}
	out := make([]string, 0, len(env))
	for _, entry := range env {
		eq := strings.IndexByte(entry, '=')
		if eq <= 0 {
			out = append(out, entry)
			continue
		}
		key := entry[:eq]
		lookup := key
		if runtime.GOOS == "windows" {
			lookup = strings.ToUpper(key)
		}
		if _, banned := drop[lookup]; banned {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// DetectCodexPackageManager inspects a resolved codex binary path and determines the most
// accurate package manager command to upgrade `@openai/codex`.
func DetectCodexPackageManager(goos, binPath string) (method string, cmdName string, args []string) {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(binPath), `\`, "/"))
	switch {
	case strings.Contains(norm, "/.bun/"):
		return "bun", "bun", []string{"install", "-g", "@openai/codex@latest"}
	case strings.Contains(norm, "/pnpm/") || strings.Contains(norm, "/pnpm-global/"):
		return "pnpm", "pnpm", []string{"add", "-g", "@openai/codex@latest"}
	case strings.Contains(norm, "/opt/homebrew/") || strings.Contains(norm, "/usr/local/cellar/") || strings.Contains(norm, "/linuxbrew/"):
		return "brew", "brew", []string{"upgrade", "codex"}
	case goos == "windows" && strings.Contains(norm, "/scoop/shims/codex") && !strings.Contains(norm, "nodejs"):
		return "scoop", "scoop", []string{"update", "codex"}
	default:
		return "npm", "npm", []string{"install", "-g", "@openai/codex@latest"}
	}
}
