package omp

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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	ompQuotaFreshTTL       = 3 * time.Minute
	ompQuotaManualFloor    = 30 * time.Second
	ompQuotaTimeout        = 20 * time.Second
	ompQuotaMaxOutputBytes = 4 * 1024 * 1024
	ompStderrDiagBytes     = 4 * 1024
)

var _ adapter.QuotaFetcher = (*Driver)(nil)

// QuotaFreshTTL returns the anti-ban freshness window for OMP quota snapshots.
func (d *Driver) QuotaFreshTTL() time.Duration {
	return ompQuotaFreshTTL
}

// QuotaManualFloor returns the minimum interval between manual OMP quota refreshes.
func (d *Driver) QuotaManualFloor() time.Duration {
	return ompQuotaManualFloor
}

// QuotaTimeout returns the subprocess timeout for `omp usage --json`.
func (d *Driver) QuotaTimeout() time.Duration {
	return ompQuotaTimeout
}

// QuotaContextFingerprint returns a deterministic SHA-256 hash covering the resolved
// `omp` binary and non-credential OMP configuration files without reading OAuth tokens
// or credential files.
func (d *Driver) QuotaContextFingerprint(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	binPath, _ := adapter.ResolveHarnessBinary(d.binaryOverride, "omp", ompFallbackDirs())
	return ompQuotaContextFingerprintForBin(binPath), nil
}

func ompQuotaContextFingerprintForBin(binPath string) string {
	// Strictly exclude OAuth/credential files; only fingerprint non-secret config and
	// binary metadata.
	var configPaths []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		configPaths = append(configPaths,
			filepath.Join(home, ".omp", "agent", "models.json"),
			filepath.Join(home, ".omp", "settings.json"),
			filepath.Join(home, ".omp", "config.json"),
			filepath.Join(home, ".pi", "agent", "models.json"),
			filepath.Join(home, ".pi", "settings.json"),
			filepath.Join(home, ".pi", "config.json"),
		)
	}
	envKeys := []string{
		"OMP_HOME",
		"PI_CODING_AGENT_DIR",
		"XDG_CONFIG_HOME",
		"XDG_DATA_HOME",
	}
	return adapter.ComputeContextFingerprint(binPath, configPaths, envKeys)
}

// FetchQuotas invokes the official read-only `omp usage --json` command (with headless
// env `PI_NO_TITLE=1`) and maps each authenticated provider report into normalized
// protocol.UsageQuotaEntry cards. Never reads OAuth credentials or calls vendor APIs directly.
func (d *Driver) FetchQuotas(ctx context.Context) (adapter.QuotaFetchResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.QuotaFetchResult{}, classifyOMPQuotaError(ctx, err, "", "")
	}

	qCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		qCtx, cancel = context.WithTimeout(ctx, d.QuotaTimeout())
		defer cancel()
	}

	args := []string{"usage", "--json"}

	var (
		binPath    string
		ctxHash    string
		rawOut     []byte
		stderrTail string
		runErr     error
	)

	if d.testQuotaRunner != nil {
		binPath, _ = adapter.ResolveHarnessBinary(d.binaryOverride, "omp", ompFallbackDirs())
		ctxHash = ompQuotaContextFingerprintForBin(binPath)
		rawOut, stderrTail, runErr = d.testQuotaRunner(qCtx, binPath, slices.Clone(args))
	} else {
		var err error
		binPath, err = adapter.ResolveHarnessBinary(d.binaryOverride, "omp", ompFallbackDirs())
		if err != nil {
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailMissingExecutable,
				Err:  err,
			}
		}
		ctxHash = ompQuotaContextFingerprintForBin(binPath)
		rawOut, stderrTail, runErr = runOMPUsageSubprocess(qCtx, binPath, args)
	}

	if runErr != nil {
		if errors.Is(runErr, os.ErrNotExist) || errors.Is(runErr, exec.ErrNotFound) {
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailMissingExecutable,
				Err:  runErr,
			}
		}
		return adapter.QuotaFetchResult{}, classifyOMPQuotaError(qCtx, runErr, string(rawOut), stderrTail)
	}

	now := time.Now().UTC()
	entries, err := parseOMPUsageJSON(rawOut, stderrTail, now)
	if err != nil {
		return adapter.QuotaFetchResult{}, err
	}

	return adapter.QuotaFetchResult{
		Entries:     entries,
		ContextHash: ctxHash,
		FetchedAt:   now,
	}, nil
}

func runOMPUsageSubprocess(ctx context.Context, binPath string, args []string) ([]byte, string, error) {
	if err := validateOMPArgs(args); err != nil {
		return nil, "", err
	}
	proc, err := adapter.StartProcess(adapter.ProcessSpec{
		Binary: binPath,
		Args:   args,
		Env:    adapter.BuildHeadlessEnv(map[string]string{"PI_NO_TITLE": "1"}, nil),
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
		b, rErr := io.ReadAll(io.LimitReader(proc.Stdout(), ompQuotaMaxOutputBytes+1))
		readCh <- readResult{out: b, err: rErr}
	}()

	var rawOut []byte
	select {
	case <-ctx.Done():
		closeCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = proc.Close(closeCtx)
		cancel()
		<-readCh
		return nil, proc.StderrTail(ompStderrDiagBytes), ctx.Err()
	case res := <-readCh:
		if res.err != nil {
			return nil, proc.StderrTail(ompStderrDiagBytes), fmt.Errorf("read omp usage stdout: %w", res.err)
		}
		if len(res.out) > ompQuotaMaxOutputBytes {
			return nil, proc.StderrTail(ompStderrDiagBytes), fmt.Errorf("omp usage stdout exceeded %d bytes", ompQuotaMaxOutputBytes)
		}
		rawOut = res.out
	}

	select {
	case <-ctx.Done():
		closeCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = proc.Close(closeCtx)
		cancel()
		return rawOut, proc.StderrTail(ompStderrDiagBytes), ctx.Err()
	case <-proc.Done():
	}

	stderrTail := proc.StderrTail(ompStderrDiagBytes)
	if waitErr := proc.WaitErr(); waitErr != nil {
		return rawOut, stderrTail, waitErr
	}
	return rawOut, stderrTail, nil
}

type ompUsagePayload struct {
	GeneratedAt          json.RawMessage         `json:"generatedAt"`
	Reports              []ompUsageReport        `json:"reports"`
	AccountsWithoutUsage []ompAccountWithoutInfo `json:"accountsWithoutUsage"`
	DisabledCredentials  []ompDisabledCredInfo   `json:"disabledCredentials"`
}

type ompUsageReport struct {
	Provider     string                 `json:"provider"`
	FetchedAt    json.RawMessage        `json:"fetchedAt"`
	Limits       []ompUsageLimit        `json:"limits"`
	ResetCredits *ompUsageResetCredits  `json:"resetCredits"`
	Notes        []string               `json:"notes"`
	Metadata     map[string]any         `json:"metadata"`
}

type ompUsageLimit struct {
	ID     string          `json:"id"`
	Label  string          `json:"label"`
	Scope  *ompUsageScope  `json:"scope"`
	Window *ompUsageWindow `json:"window"`
	Amount *ompUsageAmount `json:"amount"`
	Status string          `json:"status"`
	Notes  []string        `json:"notes"`
}

type ompUsageScope struct {
	Provider  string `json:"provider"`
	AccountID string `json:"accountId"`
	OrgID     string `json:"orgId"`
	ModelID   string `json:"modelId"`
	Tier      string `json:"tier"`
	WindowID  string `json:"windowId"`
}

type ompUsageWindow struct {
	ID         string          `json:"id"`
	Label      string          `json:"label"`
	DurationMs *float64        `json:"durationMs"`
	ResetsAt   json.RawMessage `json:"resetsAt"`
}

type ompUsageAmount struct {
	Used              *float64 `json:"used"`
	Limit             *float64 `json:"limit"`
	Remaining         *float64 `json:"remaining"`
	UsedFraction      *float64 `json:"usedFraction"`
	RemainingFraction *float64 `json:"remainingFraction"`
	Unit              string   `json:"unit"`
}

type ompUsageResetCredits struct {
	AvailableCount int64 `json:"availableCount"`
}

type ompAccountWithoutInfo struct {
	Provider  string `json:"provider"`
	Type      string `json:"type"`
	Email     string `json:"email"`
	AccountID string `json:"accountId"`
}

type ompDisabledCredInfo struct {
	Provider string `json:"provider"`
	Type     string `json:"type"`
	Email    string `json:"email"`
	Reason   string `json:"reason"`
}

func parseOMPUsageJSON(raw []byte, stderrTail string, now time.Time) ([]protocol.UsageQuotaEntry, error) {
	trimmed := extractOMPJSONObject(raw)
	if len(trimmed) == 0 {
		return nil, classifyOMPQuotaError(
			nil,
			errors.New("omp usage --json returned empty output"),
			string(raw),
			stderrTail,
		)
	}

	var payload ompUsagePayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, classifyOMPQuotaError(
			nil,
			fmt.Errorf("decode omp usage JSON: %w", err),
			string(raw),
			stderrTail,
		)
	}

	generatedAt := parseFlexibleTimestamp(payload.GeneratedAt)
	defaultFetchedAt := now.UTC()
	if generatedAt != nil {
		defaultFetchedAt = generatedAt.UTC()
	}

	if len(payload.Reports) == 0 {
		if len(payload.AccountsWithoutUsage) == 0 && len(payload.DisabledCredentials) == 0 {
			return nil, &adapter.QuotaError{
				Code: adapter.QuotaFailAuthRequired,
				Err:  errors.New("no authenticated OMP provider accounts; run `omp login`"),
			}
		}

		note := buildOMPNoReportsNote(len(payload.AccountsWithoutUsage), len(payload.DisabledCredentials))
		fetched := defaultFetchedAt
		entry := protocol.UsageQuotaEntry{
			ID:          "omp",
			Harness:     protocol.HarnessOMP,
			DisplayName: "OMP",
			Brand:       protocol.BrandOMP,
			Status:      protocol.QuotaStatusUnsupported,
			Source:      protocol.QuotaSourceOMPCLI,
			Windows:     []protocol.UsageQuotaWindow{},
			Note:        note,
			FetchedAt:   &fetched,
		}
		return []protocol.UsageQuotaEntry{entry}, nil
	}

	entries := make([]protocol.UsageQuotaEntry, 0, len(payload.Reports))
	for idx, report := range payload.Reports {
		provider := strings.TrimSpace(report.Provider)
		providerSlug := strings.ToLower(provider)
		if providerSlug == "" {
			providerSlug = "unknown"
		}

		brand := protocol.ResolveModelBrand("", "", provider, protocol.HarnessOMP)
		if brand == "" {
			brand = protocol.BrandOMP
		}

		accountRaw := firstNonEmptyString(
			metadataString(report.Metadata, "email"),
			metadataString(report.Metadata, "orgName", "org_name"),
			metadataString(report.Metadata, "accountId", "account_id"),
			firstOMPLimitAccountID(report.Limits),
		)
		planRaw := firstNonEmptyString(
			metadataString(report.Metadata, "plan"),
			metadataString(report.Metadata, "tier"),
			metadataString(report.Metadata, "subscriptionType", "subscription_type"),
			firstOMPLimitTier(report.Limits),
		)

		reportFetchedAt := defaultFetchedAt
		if parsed := parseFlexibleTimestamp(report.FetchedAt); parsed != nil {
			reportFetchedAt = parsed.UTC()
		}

		var resetCredits int64
		if report.ResetCredits != nil && report.ResetCredits.AvailableCount > 0 {
			resetCredits = report.ResetCredits.AvailableCount
		}

		windows := make([]protocol.UsageQuotaWindow, 0, len(report.Limits))
		for li, lim := range report.Limits {
			windows = append(windows, mapOMPLimitToWindow(providerSlug, li, lim))
		}

		fetchedCopy := reportFetchedAt
		entries = append(entries, protocol.UsageQuotaEntry{
			ID:                fmt.Sprintf("omp:%s:%d", providerSlug, idx),
			Harness:           protocol.HarnessOMP,
			Provider:          provider,
			DisplayName:       "OMP · " + formatProviderDisplayName(provider),
			Brand:             brand,
			AccountLabel:      protocol.MaskAccountLabel(accountRaw),
			Plan:              protocol.NormalizePlanLabel(planRaw),
			Status:            protocol.QuotaStatusReady,
			Source:            protocol.QuotaSourceOMPCLI,
			Windows:           windows,
			ResetCreditsAvail: resetCredits,
			Note:              joinTrimmedNotes(report.Notes),
			FetchedAt:         &fetchedCopy,
		})
	}

	return entries, nil
}

func mapOMPLimitToWindow(providerSlug string, idx int, lim ompUsageLimit) protocol.UsageQuotaWindow {
	var (
		windowID   string
		windowLbl  string
		durationMs *float64
		resetsAt   *time.Time
	)
	if lim.Window != nil {
		windowID = strings.TrimSpace(lim.Window.ID)
		windowLbl = strings.TrimSpace(lim.Window.Label)
		durationMs = lim.Window.DurationMs
		resetsAt = parseFlexibleTimestamp(lim.Window.ResetsAt)
	}
	var (
		scopeWindowID string
		scopeModelID  string
	)
	if lim.Scope != nil {
		scopeWindowID = strings.TrimSpace(lim.Scope.WindowID)
		scopeModelID = strings.TrimSpace(lim.Scope.ModelID)
	}

	id := strings.TrimSpace(lim.ID)
	if id == "" {
		if candidate := firstNonEmptyString(windowID, scopeWindowID); candidate != "" {
			id = fmt.Sprintf("%s:%s", providerSlug, candidate)
		} else {
			id = fmt.Sprintf("%s:%d", providerSlug, idx)
		}
	}

	var durationMinutes int64
	if isFinitePtr(durationMs) && *durationMs > 0 {
		durationMinutes = int64(math.Round(*durationMs / 60000.0))
	}

	var (
		amountUsed      *float64
		amountLimit     *float64
		amountRemaining *float64
		unit            string
	)
	if lim.Amount != nil {
		amountUsed = cloneFiniteFloatPtr(lim.Amount.Used)
		amountLimit = cloneFiniteFloatPtr(lim.Amount.Limit)
		amountRemaining = cloneFiniteFloatPtr(lim.Amount.Remaining)
		unit = strings.TrimSpace(lim.Amount.Unit)
	}

	usedPct, remPct, hasPct := resolveOMPUsedPercent(lim.Amount)
	kind := inferOMPWindowKind(firstNonEmptyString(windowID, scopeWindowID), durationMinutes, unit, firstNonEmptyString(lim.Label, windowLbl))
	label := firstNonEmptyString(lim.Label, windowLbl, defaultLabelForOMPWindowKind(kind), id)
	status := resolveOMPWindowStatus(lim.Status, usedPct, hasPct)

	return protocol.UsageQuotaWindow{
		ID:               id,
		Group:            scopeModelID,
		Label:            label,
		WindowKind:       kind,
		DurationMinutes:  durationMinutes,
		UsedPercent:      usedPct,
		RemainingPercent: remPct,
		HasPercent:       hasPct,
		AmountUsed:       amountUsed,
		AmountLimit:      amountLimit,
		AmountRemaining:  amountRemaining,
		Unit:             unit,
		ResetsAt:         resetsAt,
		Status:           status,
		Note:             joinTrimmedNotes(lim.Notes),
	}
}

// resolveOMPUsedPercent mirrors oh-my-pi's exact `resolveUsedFraction` precedence:
//  1. amount.usedFraction (0..1 -> *100)
//  2. amount.used & amount.limit > 0 (used / limit * 100)
//  3. amount.unit == "percent" & amount.used != nil (*amount.used)
//  4. amount.remainingFraction ((1 - *remainingFraction) * 100)
func resolveOMPUsedPercent(amt *ompUsageAmount) (usedPct float64, remPct float64, hasPct bool) {
	if amt == nil {
		return 0, 0, false
	}
	var rawUsed float64
	switch {
	case isFinitePtr(amt.UsedFraction):
		rawUsed = *amt.UsedFraction * 100
		hasPct = true
	case isFinitePtr(amt.Used) && isFinitePtr(amt.Limit) && *amt.Limit > 0:
		rawUsed = (*amt.Used / *amt.Limit) * 100
		hasPct = true
	case strings.EqualFold(strings.TrimSpace(amt.Unit), "percent") && isFinitePtr(amt.Used):
		rawUsed = *amt.Used
		hasPct = true
	case isFinitePtr(amt.RemainingFraction):
		rawUsed = (1 - *amt.RemainingFraction) * 100
		hasPct = true
	case strings.EqualFold(strings.TrimSpace(amt.Unit), "percent") && isFinitePtr(amt.Remaining):
		rawUsed = 100 - *amt.Remaining
		hasPct = true
	}
	if !hasPct {
		return 0, 0, false
	}
	usedPct = protocol.ClampPercent(rawUsed)
	remPct = protocol.ClampPercent(100 - usedPct)
	return usedPct, remPct, true
}

func inferOMPWindowKind(windowID string, durationMinutes int64, unit, label string) string {
	normID := strings.ToLower(strings.TrimSpace(windowID))
	switch normID {
	case "5h", "5hr", "5hour", "5-hour", "5_hour", "five_hour", "five-hour":
		return protocol.QuotaWindowKind5H
	case "7d", "week", "weekly", "1w", "7day", "7-day", "7_day":
		return protocol.QuotaWindowKindWeekly
	case "30d", "month", "monthly", "1m", "billing_cycle", "billing-cycle":
		return protocol.QuotaWindowKindMonthly
	case "spend", "budget", "credits", "extra_usage", "extra-usage":
		return protocol.QuotaWindowKindSpend
	}

	if durationMinutes > 0 {
		switch {
		case durationMinutes >= 270 && durationMinutes <= 330:
			return protocol.QuotaWindowKind5H
		case durationMinutes >= 6*24*60 && durationMinutes <= 8*24*60:
			return protocol.QuotaWindowKindWeekly
		case durationMinutes >= 27*24*60 && durationMinutes <= 32*24*60:
			return protocol.QuotaWindowKindMonthly
		}
	}

	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "usd", "dollars", "dollar", "cents", "currency", "credits", "credit":
		return protocol.QuotaWindowKindSpend
	}

	normLabel := strings.ToLower(strings.TrimSpace(label))
	switch {
	case strings.Contains(normLabel, "5h") || strings.Contains(normLabel, "5 hour") || strings.Contains(normLabel, "5-hour") || strings.Contains(normLabel, "five hour"):
		return protocol.QuotaWindowKind5H
	case strings.Contains(normLabel, "week") || strings.Contains(normLabel, "7d") || strings.Contains(normLabel, "7 day") || strings.Contains(normLabel, "7-day"):
		return protocol.QuotaWindowKindWeekly
	case strings.Contains(normLabel, "month") || strings.Contains(normLabel, "30d"):
		return protocol.QuotaWindowKindMonthly
	case strings.Contains(normLabel, "spend") || strings.Contains(normLabel, "credit") || strings.Contains(normLabel, "extra usage"):
		return protocol.QuotaWindowKindSpend
	default:
		return protocol.QuotaWindowKindCustom
	}
}

func defaultLabelForOMPWindowKind(kind string) string {
	switch kind {
	case protocol.QuotaWindowKind5H:
		return "5h"
	case protocol.QuotaWindowKindWeekly:
		return "Weekly"
	case protocol.QuotaWindowKindMonthly:
		return "Monthly"
	case protocol.QuotaWindowKindSpend:
		return "Spend"
	default:
		return ""
	}
}

func resolveOMPWindowStatus(rawStatus string, usedPct float64, hasPct bool) string {
	computed := protocol.ComputeQuotaWindowStatus(usedPct, hasPct, nil)
	explicit := normalizeOMPStatus(rawStatus)
	if !hasPct {
		if explicit != "" {
			return explicit
		}
		return computed
	}
	if statusSeverity(explicit) > statusSeverity(computed) {
		return explicit
	}
	return computed
}

func normalizeOMPStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ok", "healthy", "active":
		return protocol.QuotaWindowOK
	case "warning", "warn", "near_limit", "near-limit":
		return protocol.QuotaWindowWarning
	case "exhausted", "exceeded", "depleted", "limited", "rate_limited":
		return protocol.QuotaWindowExhausted
	case "unknown":
		return protocol.QuotaWindowUnknown
	default:
		return ""
	}
}

func statusSeverity(status string) int {
	switch status {
	case protocol.QuotaWindowOK:
		return 1
	case protocol.QuotaWindowWarning:
		return 2
	case protocol.QuotaWindowExhausted:
		return 3
	default:
		return 0
	}
}

func formatProviderDisplayName(provider string) string {
	trimmed := strings.TrimSpace(provider)
	if trimmed == "" {
		return "Provider"
	}
	switch strings.ToLower(trimmed) {
	case "openai-codex":
		return "OpenAI Codex"
	case "google-antigravity":
		return "Antigravity"
	case "google-gemini-cli":
		return "Gemini CLI"
	case "kimi-code":
		return "Kimi Code"
	case "anthropic-oauth":
		return "Anthropic"
	default:
		if norm := adapter.NormalizeProviderName(trimmed); norm != "" {
			return norm
		}
		return trimmed
	}
}

func buildOMPNoReportsNote(withoutUsageCount, disabledCount int) string {
	var parts []string
	if withoutUsageCount > 0 {
		parts = append(parts, fmt.Sprintf("%d configured OMP account(s) have no quota endpoint", withoutUsageCount))
	}
	if disabledCount > 0 {
		parts = append(parts, fmt.Sprintf("%d OMP credential(s) disabled", disabledCount))
	}
	return strings.Join(parts, "; ")
}

// parseFlexibleTimestamp parses an epoch millisecond number, epoch second number,
// or RFC3339/RFC3339Nano string into a UTC *time.Time.
func parseFlexibleTimestamp(raw json.RawMessage) *time.Time {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}

	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil
		}
		if parsed, err := time.Parse(time.RFC3339Nano, s); err == nil {
			utc := parsed.UTC()
			return &utc
		}
		if num, err := strconv.ParseFloat(s, 64); err == nil {
			return epochFloatToTime(num)
		}
		return nil
	}

	var num float64
	if err := json.Unmarshal(trimmed, &num); err != nil {
		return nil
	}
	return epochFloatToTime(num)
}

func epochFloatToTime(v float64) *time.Time {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return nil
	}
	var t time.Time
	switch {
	case v >= 1e18:
		t = time.Unix(0, int64(v)).UTC()
	case v >= 1e15:
		t = time.UnixMicro(int64(math.Round(v))).UTC()
	case v >= 1e11:
		t = time.UnixMilli(int64(math.Round(v))).UTC()
	default:
		sec, frac := math.Modf(v)
		t = time.Unix(int64(sec), int64(math.Round(frac*1e9))).UTC()
	}
	return &t
}

func metadataString(meta map[string]any, keys ...string) string {
	if len(meta) == 0 {
		return ""
	}
	for _, k := range keys {
		raw, ok := meta[k]
		if !ok || raw == nil {
			continue
		}
		if s, ok := raw.(string); ok {
			if t := strings.TrimSpace(s); t != "" {
				return t
			}
		}
	}
	return ""
}

func firstOMPLimitAccountID(limits []ompUsageLimit) string {
	for _, l := range limits {
		if l.Scope != nil {
			if id := strings.TrimSpace(l.Scope.AccountID); id != "" {
				return id
			}
		}
	}
	return ""
}

func firstOMPLimitTier(limits []ompUsageLimit) string {
	for _, l := range limits {
		if l.Scope != nil {
			if tier := strings.TrimSpace(l.Scope.Tier); tier != "" {
				return tier
			}
		}
	}
	return ""
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func joinTrimmedNotes(notes []string) string {
	out := make([]string, 0, len(notes))
	for _, n := range notes {
		if t := strings.TrimSpace(n); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, " · ")
}

func isFinitePtr(p *float64) bool {
	return p != nil && !math.IsNaN(*p) && !math.IsInf(*p, 0)
}

func cloneFiniteFloatPtr(p *float64) *float64 {
	if !isFinitePtr(p) {
		return nil
	}
	v := *p
	return &v
}

func extractOMPJSONObject(raw []byte) []byte {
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

func classifyOMPQuotaError(ctx context.Context, err error, stdoutText, stderrTail string) error {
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

	combined := strings.Join([]string{err.Error(), stderrTail, truncateOMPDiag(stdoutText, 512)}, " | ")
	detailErr := err
	if t := strings.TrimSpace(stderrTail); t != "" && !strings.Contains(err.Error(), t) {
		detailErr = fmt.Errorf("%w: %s", err, t)
	}

	if isOMPQuotaAuthErrorText(combined) {
		return &adapter.QuotaError{Code: adapter.QuotaFailAuthRequired, Err: detailErr}
	}
	if isOMPQuotaUnsupportedText(combined) {
		return &adapter.QuotaError{Code: adapter.QuotaFailUnsupported, Err: detailErr}
	}
	if isOMPQuotaTransientText(combined) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTransient, Err: detailErr}
	}
	return &adapter.QuotaError{Code: adapter.QuotaFailFailed, Err: detailErr}
}

func isOMPQuotaAuthErrorText(text string) bool {
	if adapter.IsAuthErrorText(text) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	markers := []string{
		"omp login",
		"not signed in",
		"invalid_grant",
		"invalid grant",
		"re-authenticate",
		"reauthenticate",
		"no authenticated",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func isOMPQuotaUnsupportedText(text string) bool {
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
		"unknown option",
		"unknown flag",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func isOMPQuotaTransientText(text string) bool {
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

func truncateOMPDiag(s string, maxLen int) string {
	t := strings.TrimSpace(s)
	if len(t) <= maxLen {
		return t
	}
	return t[:maxLen]
}
