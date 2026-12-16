package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	antigravityQuotaFreshTTL    = 10 * time.Minute
	antigravityQuotaManualFloor = 30 * time.Second
	antigravityQuotaTimeout     = 15 * time.Second
	quotaMaxOutputBytes         = 4 * 1024 * 1024

	minAntigravityUsageMajor = 1
	minAntigravityUsageMinor = 5
	minAntigravityUsagePatch = 22
)

var _ adapter.QuotaFetcher = (*Driver)(nil)

// QuotaFreshTTL returns the anti-ban freshness window for ACP harness quota snapshots.
func (d *Driver) QuotaFreshTTL() time.Duration {
	if d.profile.kind == protocol.HarnessDroid {
		return droidQuotaFreshTTL
	}
	return antigravityQuotaFreshTTL
}

// QuotaManualFloor returns the minimum interval between manual quota refreshes.
func (d *Driver) QuotaManualFloor() time.Duration {
	if d.profile.kind == protocol.HarnessDroid {
		return droidQuotaManualFloor
	}
	return antigravityQuotaManualFloor
}

// QuotaTimeout returns the probe timeout for a read-only quota query.
func (d *Driver) QuotaTimeout() time.Duration {
	if d.profile.kind == protocol.HarnessDroid {
		return droidQuotaTimeout
	}
	return antigravityQuotaTimeout
}

// QuotaContextFingerprint returns a deterministic SHA-256 hash covering the resolved
// binary and non-credential harness configuration metadata without reading any OAuth
// tokens or credential files.
func (d *Driver) QuotaContextFingerprint(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	binPath, _ := adapter.ResolveHarnessBinary(
		d.binaryOverride,
		d.profile.baseName,
		fallbackDirsFor(d.profile.kind),
	)
	return d.quotaContextFingerprintForBin(binPath), nil
}

func (d *Driver) quotaContextFingerprintForBin(binPath string) string {
	home, _ := os.UserHomeDir()
	appData := os.Getenv("APPDATA")
	localAppData := os.Getenv("LOCALAPPDATA")

	var configPaths []string
	var envKeys []string

	switch d.profile.kind {
	case protocol.HarnessAntigravity:
		// Strictly exclude OAuth/credential files; only fingerprint non-secret settings
		// and binary metadata.
		if home != "" {
			configPaths = append(configPaths,
				filepath.Join(home, ".gemini", "settings.json"),
				filepath.Join(home, ".gemini", "google_accounts.json"),
				filepath.Join(home, ".config", "agy", "config.json"),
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
			"AGY_CONFIG",
			"AGY_HOME",
		}

	case protocol.HarnessOpenCode:
		if home != "" {
			configPaths = append(configPaths,
				filepath.Join(home, ".config", "opencode", "opencode.json"),
				filepath.Join(home, ".config", "opencode", "opencode.jsonc"),
			)
		}
		if xdgCfg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdgCfg != "" {
			configPaths = append(configPaths, filepath.Join(xdgCfg, "opencode", "opencode.json"))
		}
		if ocCfg := strings.TrimSpace(os.Getenv("OPENCODE_CONFIG")); ocCfg != "" {
			configPaths = append(configPaths, ocCfg)
		}
		if runtime.GOOS == "windows" && appData != "" {
			configPaths = append(configPaths, filepath.Join(appData, "opencode", "opencode.json"))
		}
		envKeys = []string{
			"OPENCODE_CONFIG",
			"XDG_CONFIG_HOME",
		}

	case protocol.HarnessDroid:
		// Strictly exclude auth.v2.keyring / auth.v2.file / auth.v2.key from
		// ComputeContextFingerprint so no secret bytes are ever read during
		// fingerprinting; only non-secret os.Stat metadata of auth files is
		// mixed in below via droidQuotaFingerprint.
		if home != "" {
			configPaths = append(configPaths,
				filepath.Join(home, ".factory", "settings.json"),
				filepath.Join(home, ".factory", "host.json"),
			)
		}
		if xdgCfg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdgCfg != "" {
			configPaths = append(configPaths, filepath.Join(xdgCfg, "factory", "settings.json"))
		}
		if factoryHome := strings.TrimSpace(os.Getenv("FACTORY_HOME")); factoryHome != "" {
			configPaths = append(configPaths,
				filepath.Join(factoryHome, "settings.json"),
				filepath.Join(factoryHome, "host.json"),
			)
		}
		if hooks := d.getDroidTestHooks(); strings.TrimSpace(hooks.factoryDir) != "" {
			configPaths = append(configPaths,
				filepath.Join(hooks.factoryDir, "settings.json"),
				filepath.Join(hooks.factoryDir, "host.json"),
			)
		}
		envKeys = []string{
			"FACTORY_HOME",
			"FACTORY_DISABLE_KEYRING",
			"FACTORY_API_URL",
			"XDG_CONFIG_HOME",
		}
		baseHash := adapter.ComputeContextFingerprint(binPath, configPaths, envKeys)
		return d.droidQuotaFingerprint(baseHash)
	}

	return adapter.ComputeContextFingerprint(binPath, configPaths, envKeys)
}

// FetchQuotas queries remaining subscription quotas strictly read-only:
//
//   - Antigravity (`agy`): runs `agy usage --json` (agy >= 1.5.22), unconditionally blocking
//     `-p`, `--print`, and `--prompt` via adapter.ValidateAntigravityUsageArgs.
//   - Droid (`droid`): reuses Droid CLI's existing v2 session token read-only to query
//     `GET /api/billing/limits` with zero OAuth login/refresh or credential writes.
//   - OpenCode: returns QuotaFailUnsupported immediately with zero subprocess spawns.
func (d *Driver) FetchQuotas(ctx context.Context) (adapter.QuotaFetchResult, error) {
	switch d.profile.kind {
	case protocol.HarnessDroid:
		return d.fetchDroidQuotas(ctx)
	case protocol.HarnessOpenCode:
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailUnsupported,
			Err:  errors.New("OpenCode CLI does not expose a headless subscription quota command; check usage in OpenCode Console"),
		}
	case protocol.HarnessAntigravity:
		return d.fetchAntigravityQuotas(ctx)
	default:
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailUnsupported,
			Err:  fmt.Errorf("unsupported ACP harness kind %q for subscription quota", d.profile.kind),
		}
	}
}

func (d *Driver) fetchAntigravityQuotas(ctx context.Context) (adapter.QuotaFetchResult, error) {
	args := adapter.AntigravityUsageArgs()
	if d.testUsageArgsOverride != nil {
		args = slices.Clone(d.testUsageArgsOverride)
	}
	// NON-NEGOTIABLE COMPLIANCE GATE (#1): unconditionally enforce exact read-only
	// `usage --json` and block `-p`/`--print`/`--prompt` BEFORE resolving or spawning.
	if err := adapter.ValidateAntigravityUsageArgs(args); err != nil {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
			Err:  err,
		}
	}

	if err := ctx.Err(); err != nil {
		return adapter.QuotaFetchResult{}, classifyAntigravityQuotaError(ctx, err, "", "")
	}

	qCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		qCtx, cancel = context.WithTimeout(ctx, d.QuotaTimeout())
		defer cancel()
	}

	var (
		binPath    string
		ctxHash    string
		rawOut     []byte
		stderrTail string
		runErr     error
	)

	if d.testQuotaRunner != nil {
		if ver := strings.TrimSpace(d.testQuotaVersion); ver != "" {
			if err := checkAntigravityUsageMinVersion(ver); err != nil {
				return adapter.QuotaFetchResult{}, err
			}
		}
		// NON-NEGOTIABLE COMPLIANCE GATE (#2): re-verify before invoking test runner.
		if err := adapter.ValidateAntigravityUsageArgs(args); err != nil {
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailFailed,
				Err:  err,
			}
		}
		binPath, _ = adapter.ResolveHarnessBinary(
			d.binaryOverride,
			d.profile.baseName,
			fallbackDirsFor(d.profile.kind),
		)
		ctxHash = d.quotaContextFingerprintForBin(binPath)
		rawOut, stderrTail, runErr = d.testQuotaRunner(qCtx, binPath, slices.Clone(args))
	} else {
		// NON-NEGOTIABLE COMPLIANCE GATE (#2): re-verify prior to binary resolution & spawn.
		if err := adapter.ValidateAntigravityUsageArgs(args); err != nil {
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailFailed,
				Err:  err,
			}
		}
		var err error
		binPath, err = adapter.ResolveHarnessBinary(
			d.binaryOverride,
			d.profile.baseName,
			fallbackDirsFor(d.profile.kind),
		)
		if err != nil {
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailMissingExecutable,
				Err:  err,
			}
		}
		ctxHash = d.quotaContextFingerprintForBin(binPath)

		verCtx, verCancel := context.WithTimeout(qCtx, defaultProbeTimeout)
		ver, ok := d.runVersionProbe(verCtx, binPath)
		verCancel()
		if ok && strings.TrimSpace(ver) != "" {
			if err := checkAntigravityUsageMinVersion(ver); err != nil {
				return adapter.QuotaFetchResult{}, err
			}
		}
		if err := qCtx.Err(); err != nil {
			return adapter.QuotaFetchResult{}, classifyAntigravityQuotaError(qCtx, err, "", "")
		}

		rawOut, stderrTail, runErr = d.runAntigravityUsageSubprocess(qCtx, binPath, args)
	}

	if runErr != nil {
		if errors.Is(runErr, os.ErrNotExist) || errors.Is(runErr, exec.ErrNotFound) {
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailMissingExecutable,
				Err:  runErr,
			}
		}
		return adapter.QuotaFetchResult{}, classifyAntigravityQuotaError(qCtx, runErr, string(rawOut), stderrTail)
	}

	now := time.Now().UTC()
	entry, err := parseAntigravityUsageJSON(rawOut, stderrTail, now)
	if err != nil {
		return adapter.QuotaFetchResult{}, err
	}

	return adapter.QuotaFetchResult{
		Entries:     []protocol.UsageQuotaEntry{entry},
		ContextHash: ctxHash,
		FetchedAt:   now,
	}, nil
}

func (d *Driver) runAntigravityUsageSubprocess(ctx context.Context, binPath string, args []string) ([]byte, string, error) {
	// NON-NEGOTIABLE COMPLIANCE GATE (#3): immediately prior to subprocess spawn.
	if err := adapter.ValidateAntigravityUsageArgs(args); err != nil {
		return nil, "", err
	}
	if d.testSpawnAttempted != nil {
		d.testSpawnAttempted(binPath, slices.Clone(args))
	}

	env := adapter.BuildHeadlessEnv(d.profile.defaultEnv, d.testProbeEnv)
	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: binPath,
		Args:   args,
		Env:    env,
	})
	if err != nil {
		return nil, "", err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_ = proc.Close(closeCtx)
	}()

	_ = proc.Stdin().Close()

	type readResult struct {
		out []byte
		err error
	}
	readCh := make(chan readResult, 1)
	go func() {
		b, rErr := io.ReadAll(io.LimitReader(proc.Stdout(), quotaMaxOutputBytes+1))
		readCh <- readResult{out: b, err: rErr}
	}()

	var rawOut []byte
	select {
	case <-ctx.Done():
		closeCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = proc.Close(closeCtx)
		cancel()
		<-readCh
		return nil, proc.StderrTail(stderrDiagnosticBytes), ctx.Err()
	case res := <-readCh:
		if res.err != nil {
			return nil, proc.StderrTail(stderrDiagnosticBytes), fmt.Errorf("read agy usage stdout: %w", res.err)
		}
		if len(res.out) > quotaMaxOutputBytes {
			return nil, proc.StderrTail(stderrDiagnosticBytes), fmt.Errorf("agy usage stdout exceeded %d bytes", quotaMaxOutputBytes)
		}
		rawOut = res.out
	}

	select {
	case <-ctx.Done():
		closeCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = proc.Close(closeCtx)
		cancel()
		return rawOut, proc.StderrTail(stderrDiagnosticBytes), ctx.Err()
	case <-proc.Done():
	}

	stderrTail := proc.StderrTail(stderrDiagnosticBytes)
	if waitErr := proc.WaitErr(); waitErr != nil {
		return rawOut, stderrTail, waitErr
	}
	return rawOut, stderrTail, nil
}

type agyUsagePayload struct {
	ConversationID string           `json:"conversation_id"`
	Status         string           `json:"status"`
	Response       string           `json:"response"`
	Error          string           `json:"error"`
	Message        string           `json:"message"`
	Command        *agyUsageCommand `json:"command"`
}

type agyUsageCommand struct {
	Name string        `json:"name"`
	Data *agyUsageData `json:"data"`
}

type agyUsageData struct {
	Description string          `json:"description"`
	Groups      []agyUsageGroup `json:"groups"`
}

type agyUsageGroup struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Buckets     []agyUsageBucket `json:"buckets"`
}

type agyUsageBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

func parseAntigravityUsageJSON(raw []byte, stderrTail string, now time.Time) (protocol.UsageQuotaEntry, error) {
	trimmed := extractJSONObject(raw)
	if len(trimmed) == 0 {
		return protocol.UsageQuotaEntry{}, classifyAntigravityQuotaError(
			nil,
			errors.New("agy usage --json returned empty output"),
			string(raw),
			stderrTail,
		)
	}

	var payload agyUsagePayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return protocol.UsageQuotaEntry{}, classifyAntigravityQuotaError(
			nil,
			fmt.Errorf("decode agy usage JSON: %w", err),
			string(raw),
			stderrTail,
		)
	}

	if !strings.EqualFold(strings.TrimSpace(payload.Status), "SUCCESS") {
		diag := joinNonEmpty(" | ", payload.Error, payload.Message, payload.Response)
		if diag == "" {
			diag = fmt.Sprintf("agy usage returned status %q", strings.TrimSpace(payload.Status))
		}
		return protocol.UsageQuotaEntry{}, classifyAntigravityQuotaError(
			nil,
			errors.New(diag),
			diag,
			stderrTail,
		)
	}

	if payload.Command == nil || payload.Command.Data == nil {
		diag := joinNonEmpty(" | ", payload.Error, payload.Message, payload.Response)
		if diag == "" {
			diag = "agy usage JSON missing command.data"
		}
		return protocol.UsageQuotaEntry{}, classifyAntigravityQuotaError(
			nil,
			errors.New(diag),
			diag,
			stderrTail,
		)
	}

	fetchedAt := now.UTC()
	windows := make([]protocol.UsageQuotaWindow, 0)

	for gi, grp := range payload.Command.Data.Groups {
		groupName := strings.TrimSpace(grp.Name)
		groupDesc := strings.TrimSpace(grp.Description)

		buckets := slices.Clone(grp.Buckets)
		sort.SliceStable(buckets, func(i, j int) bool {
			return agyBucketWindowRank(buckets[i].Window) < agyBucketWindowRank(buckets[j].Window)
		})

		for bi, b := range buckets {
			winSlug := strings.ToLower(strings.TrimSpace(b.Window))
			id := strings.TrimSpace(b.ID)
			if id == "" {
				if groupName != "" && winSlug != "" {
					id = groupName + ":" + winSlug
				} else if winSlug != "" {
					id = fmt.Sprintf("group-%d:%s", gi, winSlug)
				} else {
					id = fmt.Sprintf("group-%d:%d", gi, bi)
				}
			}

			var (
				kind        string
				label       string
				durationMin int64
			)
			switch winSlug {
			case "5h":
				kind = protocol.QuotaWindowKind5H
				label = "5h"
				durationMin = 300
			case "weekly":
				kind = protocol.QuotaWindowKindWeekly
				label = "Weekly"
				durationMin = 10080
			case "monthly":
				kind = protocol.QuotaWindowKindMonthly
				label = strings.TrimSpace(b.Name)
				if label == "" {
					label = "Monthly"
				}
			default:
				kind = protocol.QuotaWindowKindCustom
				label = strings.TrimSpace(b.Name)
				if label == "" {
					label = strings.TrimSpace(b.Window)
				}
				if label == "" {
					label = id
				}
			}

			var (
				remPct  float64
				usedPct float64
				hasPct  bool
			)
			if b.RemainingFraction != nil && !math.IsNaN(*b.RemainingFraction) && !math.IsInf(*b.RemainingFraction, 0) {
				remPct = protocol.ClampPercent(*b.RemainingFraction * 100)
				usedPct = protocol.ClampPercent(100 - remPct)
				hasPct = true
			}

			var resetsAt *time.Time
			if rt := strings.TrimSpace(b.ResetTime); rt != "" {
				if parsed, err := time.Parse(time.RFC3339Nano, rt); err == nil {
					utc := parsed.UTC()
					resetsAt = &utc
				}
			}

			windows = append(windows, protocol.UsageQuotaWindow{
				ID:               id,
				Group:            groupName,
				GroupDescription: groupDesc,
				Label:            label,
				WindowKind:       kind,
				DurationMinutes:  durationMin,
				UsedPercent:      usedPct,
				RemainingPercent: remPct,
				HasPercent:       hasPct,
				ResetsAt:         resetsAt,
				Status:           protocol.ComputeQuotaWindowStatus(usedPct, hasPct, nil),
				Note:             strings.TrimSpace(b.Description),
			})
		}
	}

	return protocol.UsageQuotaEntry{
		ID:          "agy",
		Harness:     protocol.HarnessAntigravity,
		Provider:    "google-antigravity",
		DisplayName: "Antigravity",
		Brand:       protocol.BrandAntigravity,
		Status:      protocol.QuotaStatusReady,
		Source:      protocol.QuotaSourceAgyCLI,
		Windows:     windows,
		Note:        strings.TrimSpace(payload.Command.Data.Description),
		FetchedAt:   &fetchedAt,
	}, nil
}

func agyBucketWindowRank(window string) int {
	switch strings.ToLower(strings.TrimSpace(window)) {
	case "5h":
		return 0
	case "weekly":
		return 1
	default:
		return 2
	}
}

func checkAntigravityUsageMinVersion(rawVersion string) error {
	maj, min, pat, ok := parseSemver(rawVersion)
	if !ok {
		return nil
	}
	if !semverAtLeast(maj, min, pat, minAntigravityUsageMajor, minAntigravityUsageMinor, minAntigravityUsagePatch) {
		return &adapter.QuotaError{
			Code: adapter.QuotaFailUnsupported,
			Err: fmt.Errorf(
				"Antigravity %s does not support `agy usage --json` (requires >= %d.%d.%d)",
				strings.TrimSpace(rawVersion),
				minAntigravityUsageMajor,
				minAntigravityUsageMinor,
				minAntigravityUsagePatch,
			),
		}
	}
	return nil
}

// parseSemver extracts the first X.Y(.Z) semantic version triple from a CLI `--version` string.
func parseSemver(raw string) (major, minor, patch int, ok bool) {
	s := strings.TrimSpace(raw)
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			continue
		}
		if i > 0 && isAlphaNum(s[i-1]) && s[i-1] != 'v' && s[i-1] != 'V' {
			continue
		}
		j := i
		for j < len(s) && ((s[j] >= '0' && s[j] <= '9') || s[j] == '.') {
			j++
		}
		token := strings.TrimRight(s[i:j], ".")
		parts := strings.Split(token, ".")
		if len(parts) < 2 || len(parts) > 3 {
			i = j
			continue
		}
		maj, err1 := strconv.Atoi(parts[0])
		min, err2 := strconv.Atoi(parts[1])
		pat := 0
		var err3 error
		if len(parts) == 3 {
			pat, err3 = strconv.Atoi(parts[2])
		}
		if err1 == nil && err2 == nil && err3 == nil {
			return maj, min, pat, true
		}
		i = j
	}
	return 0, 0, 0, false
}

func isAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func semverAtLeast(maj, min, pat, wantMaj, wantMin, wantPat int) bool {
	if maj != wantMaj {
		return maj > wantMaj
	}
	if min != wantMin {
		return min > wantMin
	}
	return pat >= wantPat
}

func classifyAntigravityQuotaError(ctx context.Context, err error, stdoutText, stderrTail string) error {
	if err == nil {
		return nil
	}
	var existing *adapter.QuotaError
	if errors.As(err, &existing) {
		return existing
	}
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTimeout, Err: err}
	}
	if errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTransient, Err: err}
	}

	// If stdout contains a JSON error envelope, surface its human-readable error text too.
	jsonDiag := ""
	if candidate := extractJSONObject([]byte(stdoutText)); len(candidate) > 0 {
		var p agyUsagePayload
		if json.Unmarshal(candidate, &p) == nil {
			jsonDiag = joinNonEmpty(" | ", p.Error, p.Message, p.Response)
		}
	}

	combined := joinNonEmpty(" | ", err.Error(), jsonDiag, stderrTail, truncateDiag(stdoutText, 512))
	detailErr := err
	if diag := joinNonEmpty(" | ", jsonDiag, stderrTail); diag != "" && !strings.Contains(err.Error(), diag) {
		detailErr = fmt.Errorf("%w: %s", err, diag)
	}

	if isQuotaAuthErrorText(combined) {
		return &adapter.QuotaError{Code: adapter.QuotaFailAuthRequired, Err: detailErr}
	}
	if isQuotaUnsupportedCommandText(combined) {
		return &adapter.QuotaError{Code: adapter.QuotaFailUnsupported, Err: detailErr}
	}
	if isQuotaTransientErrorText(combined) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTransient, Err: detailErr}
	}
	return &adapter.QuotaError{Code: adapter.QuotaFailFailed, Err: detailErr}
}

func isQuotaAuthErrorText(text string) bool {
	if adapter.IsAuthErrorText(text) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	extraMarkers := []string{
		"not signed in",
		"sign in to",
		"re-authenticate",
		"reauthenticate",
		"invalid_grant",
		"invalid grant",
		"run agy auth",
		"run agy login",
		"agy auth",
		"agy login",
		"no active account",
		"account not authenticated",
	}
	for _, m := range extraMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func isQuotaUnsupportedCommandText(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	markers := []string{
		"unknown command",
		"unrecognized command",
		"unknown subcommand",
		"unrecognized subcommand",
		"invalid command",
		"invalid subcommand",
		"no such command",
		"not a valid command",
		"unknown option",
		"unknown flag",
		"unrecognized option",
		"unrecognized flag",
		"does not support `agy usage",
		"usage command is not supported",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func isQuotaTransientErrorText(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	markers := []string{
		"rate limit",
		"rate_limit",
		"ratelimit",
		"too many requests",
		"http 429",
		"status 429",
		"429 ",
		"resource_exhausted",
		"resource exhausted",
		"temporarily unavailable",
		"service unavailable",
		"bad gateway",
		"gateway timeout",
		"502 ",
		"503 ",
		"504 ",
		"connection refused",
		"connection reset",
		"network error",
		"econnrefused",
		"econnreset",
		"etimedout",
		"enotfound",
		"eai_again",
		"dial tcp",
		"tls handshake",
		"timed out",
		"try again later",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func extractJSONObject(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if json.Valid(trimmed) {
		return trimmed
	}
	start := bytes.IndexByte(trimmed, '{')
	end := bytes.LastIndexByte(trimmed, '}')
	if start >= 0 && end > start {
		candidate := trimmed[start : end+1]
		if json.Valid(candidate) {
			return candidate
		}
	}
	return trimmed
}

func joinNonEmpty(sep string, parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, sep)
}

func truncateDiag(s string, maxLen int) string {
	t := strings.TrimSpace(s)
	if len(t) <= maxLen {
		return t
	}
	return t[:maxLen]
}
