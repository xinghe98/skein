package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultQuotaFreshTTL    = 2 * time.Minute
	defaultQuotaManualFloor = 15 * time.Second
	defaultQuotaTimeout     = 15 * time.Second
)

var _ adapter.QuotaFetcher = (*Driver)(nil)

// --- Codex App-Server v2 Account & Rate-Limit Wire Schemas ---

type accountReadParams struct {
	RefreshToken bool `json:"refreshToken"`
}

type accountRateLimitsReadParams struct{}

// codexFlexString decodes a JSON string or number into a string for resilient
// parsing of balance / spend limit fields across Codex CLI releases.
type codexFlexString string

func (s *codexFlexString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*s = ""
		return nil
	}
	if trimmed[0] == '"' {
		var str string
		if err := json.Unmarshal(trimmed, &str); err != nil {
			return err
		}
		*s = codexFlexString(str)
		return nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&num); err != nil {
		return err
	}
	*s = codexFlexString(num.String())
	return nil
}

type codexAccount struct {
	Type          string  `json:"type"`
	Email         *string `json:"email,omitempty"`
	PlanType      string  `json:"planType,omitempty"`
	WorkspaceName *string `json:"workspaceName,omitempty"`
}

type codexAccountReadResult struct {
	Account            *codexAccount `json:"account,omitempty"`
	RequiresOpenaiAuth bool          `json:"requiresOpenaiAuth,omitempty"`
	UserID             *string       `json:"userId,omitempty"`
}

type codexAccountRateLimitsResult struct {
	AccountID             *string                            `json:"accountId,omitempty"`
	OrdinaryUsageAllowed  *bool                              `json:"ordinaryUsageAllowed,omitempty"`
	RateLimits            *codexRateLimitSnapshot            `json:"rateLimits,omitempty"`
	RateLimitsByLimitID   map[string]*codexRateLimitSnapshot `json:"rateLimitsByLimitId,omitempty"`
	RateLimitResetCredits *codexRateLimitResetCredits        `json:"rateLimitResetCredits,omitempty"`
}

type codexRateLimitResetCredits struct {
	AvailableCount int64             `json:"availableCount"`
	Credits        []json.RawMessage `json:"credits,omitempty"`
}

type codexRateLimitSnapshot struct {
	LimitID              *string               `json:"limitId,omitempty"`
	LimitName            *string               `json:"limitName,omitempty"`
	NormalModelSlug      *string               `json:"normalModelSlug,omitempty"`
	PlanType             *string               `json:"planType,omitempty"`
	Primary              *codexRateLimitWindow `json:"primary,omitempty"`
	Secondary            *codexRateLimitWindow `json:"secondary,omitempty"`
	Credits              *codexCreditsSnapshot `json:"credits,omitempty"`
	IndividualLimit      *codexIndividualLimit `json:"individualLimit,omitempty"`
	RateLimitReachedType *string               `json:"rateLimitReachedType,omitempty"`
	SpendControlReached  *bool                 `json:"spendControlReached,omitempty"`
}

type codexRateLimitWindow struct {
	UsedPercent        float64 `json:"usedPercent"`
	WindowDurationMins *int64  `json:"windowDurationMins,omitempty"`
	ResetsAt           *int64  `json:"resetsAt,omitempty"`
}

type codexCreditsSnapshot struct {
	HasCredits bool             `json:"hasCredits"`
	Unlimited  bool             `json:"unlimited"`
	Balance    *codexFlexString `json:"balance,omitempty"`
}

type codexIndividualLimit struct {
	Limit            codexFlexString `json:"limit"`
	Used             codexFlexString `json:"used"`
	RemainingPercent float64         `json:"remainingPercent"`
	ResetsAt         *int64          `json:"resetsAt,omitempty"`
}

type accountRateLimitsUpdatedNotification struct {
	RateLimits            *codexRateLimitSnapshot            `json:"rateLimits,omitempty"`
	RateLimitsByLimitID   map[string]*codexRateLimitSnapshot `json:"rateLimitsByLimitId,omitempty"`
	RateLimitResetCredits *codexRateLimitResetCredits        `json:"rateLimitResetCredits,omitempty"`
}

type codexRPCMethodError struct {
	Method  string
	Code    int
	Message string
}

func (e *codexRPCMethodError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("codex %s failed (%d): %s", e.Method, e.Code, e.Message)
}

// --- adapter.QuotaFetcher Implementation on *Driver ---

// QuotaFreshTTL returns how long a cached Codex quota snapshot stays fresh before background refresh.
func (d *Driver) QuotaFreshTTL() time.Duration {
	return defaultQuotaFreshTTL
}

// QuotaManualFloor returns the minimum interval between manual forced refreshes.
func (d *Driver) QuotaManualFloor() time.Duration {
	return defaultQuotaManualFloor
}

// QuotaTimeout returns the default timeout for a single Codex quota RPC probe.
func (d *Driver) QuotaTimeout() time.Duration {
	return defaultQuotaTimeout
}

// QuotaContextFingerprint delegates to ContextFingerprint so quota cache invalidation
// tracks binary and Codex configuration changes without ever reading token contents.
func (d *Driver) QuotaContextFingerprint(ctx context.Context) (string, error) {
	return d.ContextFingerprint(ctx)
}

// FetchQuotas spawns `codex app-server --listen stdio:// -c analytics.enabled=false`
// and queries `account/read` (best-effort) + `account/rateLimits/read` exclusively over
// JSON-RPC stdio without reading auth tokens or making direct vendor HTTP calls.
func (d *Driver) FetchQuotas(ctx context.Context) (adapter.QuotaFetchResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.QuotaFetchResult{}, classifyCodexQuotaError(ctx, err, "", nil)
	}

	fetchCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		fetchCtx, cancel = context.WithTimeout(ctx, d.QuotaTimeout())
		defer cancel()
	}

	bin, err := adapter.ResolveHarnessBinary(d.binaryOverride, "codex", codexFallbackDirs())
	if err != nil {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailMissingExecutable,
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
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailMissingExecutable,
				Err:  err,
			}
		}
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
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
				case <-fetchCtx.Done():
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
					return nil, &codexRPCMethodError{
						Method:  method,
						Code:    env.Error.Code,
						Message: env.Error.Message,
					}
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

			case <-fetchCtx.Done():
				return nil, fetchCtx.Err()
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
		return adapter.QuotaFetchResult{}, classifyCodexQuotaError(fetchCtx, err, proc.StderrTail(stderrCrashTailBytes), nil)
	}
	if err := writeFrame(codexClientNotification{Method: "initialized"}); err != nil {
		return adapter.QuotaFetchResult{}, classifyCodexQuotaError(fetchCtx, err, proc.StderrTail(stderrCrashTailBytes), nil)
	}

	// Best-effort account/read (refreshToken: false) to capture masked account identity,
	// plan type, and detect unauthenticated or non-subscription (API key / Bedrock / GCP) modes.
	var acct *codexAccount
	if rawAcct, err := call("account/read", accountReadParams{RefreshToken: false}); err == nil {
		var acctRes codexAccountReadResult
		if json.Unmarshal(rawAcct, &acctRes) == nil {
			if acctRes.Account == nil {
				return adapter.QuotaFetchResult{}, &adapter.QuotaError{
					Code: adapter.QuotaFailAuthRequired,
					Err:  errors.New("codex account authentication required (sign in with `codex login`)"),
				}
			}
			acct = acctRes.Account
		}
	} else if fetchCtx.Err() != nil {
		return adapter.QuotaFetchResult{}, classifyCodexQuotaError(fetchCtx, err, proc.StderrTail(stderrCrashTailBytes), nil)
	}

	rawLimits, err := call("account/rateLimits/read", accountRateLimitsReadParams{})
	if err != nil {
		return adapter.QuotaFetchResult{}, classifyCodexQuotaError(fetchCtx, err, proc.StderrTail(stderrCrashTailBytes), acct)
	}

	var rateRes codexAccountRateLimitsResult
	if err := json.Unmarshal(rawLimits, &rateRes); err != nil {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
			Err:  fmt.Errorf("codex account/rateLimits/read decode failed: %w", err),
		}
	}

	now := time.Now().UTC()
	entry := buildCodexQuotaEntry(acct, &rateRes, protocol.QuotaSourceCodexRPC, now)
	if isNonSubscriptionAccountType(acct) && len(entry.Windows) == 0 && entry.CreditsBalance == "" && !entry.CreditsUnlimited {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailUnsupported,
			Err:  fmt.Errorf("Codex subscription quotas require ChatGPT subscription login (`codex login`), not %s mode", describeCodexAccountType(acct.Type)),
		}
	}

	return adapter.QuotaFetchResult{
		Entries:     []protocol.UsageQuotaEntry{entry},
		ContextHash: ctxHash,
		FetchedAt:   now,
	}, nil
}

// --- Error Classification ---

func isNonSubscriptionAccountType(acct *codexAccount) bool {
	if acct == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(acct.Type)) {
	case "apikey", "api_key", "amazonbedrock", "amazon_bedrock", "gcp":
		return true
	default:
		return false
	}
}

func describeCodexAccountType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "apikey", "api_key":
		return "API key"
	case "amazonbedrock", "amazon_bedrock":
		return "Amazon Bedrock"
	case "gcp":
		return "GCP"
	default:
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return "API key"
		}
		return trimmed
	}
}

func classifyCodexQuotaError(ctx context.Context, err error, stderrTail string, acct *codexAccount) error {
	if err == nil {
		return nil
	}
	var existing *adapter.QuotaError
	if errors.As(err, &existing) {
		return existing
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
		return &adapter.QuotaError{Code: adapter.QuotaFailMissingExecutable, Err: err}
	}
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTimeout, Err: err}
	}

	upstreamText := err.Error()
	rpcCode := 0
	var rpcErr *codexRPCMethodError
	if errors.As(err, &rpcErr) {
		upstreamText = rpcErr.Message
		rpcCode = rpcErr.Code
	}

	if isTimeoutErrorText(upstreamText) || isTimeoutErrorText(stderrTail) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTimeout, Err: err}
	}

	// Non-subscription auth modes (apiKey / amazonBedrock / gcp): Codex rejects
	// account/rateLimits/read with auth or unsupported errors because subscription
	// rate limits only exist for ChatGPT subscription logins.
	if isNonSubscriptionAccountType(acct) {
		if rpcCode == protocol.CodeMethodNotFound ||
			rpcCode == -32600 ||
			isCodexAuthErrorText(upstreamText) ||
			isCodexAuthErrorText(stderrTail) ||
			isCodexUnsupportedErrorText(upstreamText) ||
			isCodexUnsupportedErrorText(stderrTail) {
			return &adapter.QuotaError{
				Code: adapter.QuotaFailUnsupported,
				Err: fmt.Errorf(
					"Codex subscription quotas require ChatGPT subscription login (`codex login`), not %s mode: %w",
					describeCodexAccountType(acct.Type),
					err,
				),
			}
		}
	}

	if rpcCode == protocol.CodeMethodNotFound || isCodexUnsupportedErrorText(upstreamText) {
		return &adapter.QuotaError{Code: adapter.QuotaFailUnsupported, Err: err}
	}

	if isCodexAuthErrorText(upstreamText) || isCodexAuthErrorText(stderrTail) {
		return &adapter.QuotaError{Code: adapter.QuotaFailAuthRequired, Err: err}
	}

	if isCodexTransientErrorText(upstreamText) || isCodexTransientErrorText(stderrTail) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTransient, Err: err}
	}

	return &adapter.QuotaError{Code: adapter.QuotaFailFailed, Err: err}
}

func isTimeoutErrorText(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	for _, marker := range []string{
		"deadline exceeded",
		"timed out",
		"i/o timeout",
		"request timeout",
		"timeout waiting",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isCodexAuthErrorText(text string) bool {
	if adapter.IsAuthErrorText(text) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	for _, marker := range []string{
		"re-authenticate",
		"reauthenticate",
		"login expired",
		"http 401",
		"status 401",
		"401 unauthorized",
		"not signed in",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isCodexUnsupportedErrorText(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	for _, marker := range []string{
		"method not found",
		"not supported",
		"unsupported",
		"only available for chatgpt",
		"only supported for chatgpt",
		"requires chatgpt",
		"chatgpt subscription",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isCodexTransientErrorText(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	for _, marker := range []string{
		"429",
		"too many requests",
		"rate limit exceeded",
		"rate_limit_exceeded",
		"rate limited",
		"retry after",
		"retry-after",
		"temporarily unavailable",
		"temporary failure",
		"transient",
		"service unavailable",
		"bad gateway",
		"gateway timeout",
		"http 500",
		"http 502",
		"http 503",
		"http 504",
		"status 500",
		"status 502",
		"status 503",
		"status 504",
		"502 bad",
		"503 service",
		"504 gateway",
		"internal server error",
		"overloaded",
		"connection refused",
		"connection reset",
		"connection closed",
		"broken pipe",
		"tls handshake",
		"no such host",
		"dns",
		"network error",
		"network unreachable",
		"dial tcp",
		"try again",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// --- Normalization & Sparse Snapshot Merging ---

func buildCodexQuotaEntry(
	acct *codexAccount,
	res *codexAccountRateLimitsResult,
	source string,
	fetchedAt time.Time,
) protocol.UsageQuotaEntry {
	if fetchedAt.IsZero() {
		fetchedAt = time.Now().UTC()
	} else {
		fetchedAt = fetchedAt.UTC()
	}

	entry := protocol.UsageQuotaEntry{
		ID:           "codex",
		Harness:      protocol.HarnessCodex,
		Provider:     "openai",
		DisplayName:  "Codex CLI",
		Brand:        protocol.BrandCodex,
		AccountLabel: formatCodexAccountLabel(acct),
		Status:       protocol.QuotaStatusReady,
		Source:       source,
		Windows:      []protocol.UsageQuotaWindow{},
		FetchedAt:    &fetchedAt,
	}

	if res == nil {
		if acct != nil {
			entry.Plan = protocol.NormalizePlanLabel(acct.PlanType)
		}
		return entry
	}

	sortedKeys := make([]string, 0, len(res.RateLimitsByLimitID))
	for k := range res.RateLimitsByLimitID {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Strings(sortedKeys)

	primarySnap := cloneCodexRateLimitSnapshot(res.RateLimits)
	dedupKeys := make(map[string]bool)

	// If backward-compatible `rateLimits` is omitted, promote the canonical "codex" bucket if present.
	if primarySnap == nil {
		for _, k := range sortedKeys {
			cand := res.RateLimitsByLimitID[k]
			if cand == nil {
				continue
			}
			if normalizeLimitID(k) == "codex" || normalizeLimitID(derefString(cand.LimitID)) == "codex" {
				primarySnap = cloneCodexRateLimitSnapshot(cand)
				dedupKeys[k] = true
				break
			}
		}
	}

	// Deduplicate primary view against matching entries in `rateLimitsByLimitId` while
	// filling in any metadata omitted on the primary snapshot (e.g. credits/planType/individualLimit).
	if primarySnap != nil {
		primaryLimitID := normalizeLimitID(derefString(primarySnap.LimitID))
		for _, k := range sortedKeys {
			if dedupKeys[k] {
				continue
			}
			cand := res.RateLimitsByLimitID[k]
			if cand == nil {
				continue
			}
			normKey := normalizeLimitID(k)
			candID := normalizeLimitID(derefString(cand.LimitID))
			matchesPrimary := false
			switch {
			case primaryLimitID != "" && (normKey == primaryLimitID || candID == primaryLimitID):
				matchesPrimary = true
			case primaryLimitID == "" && (normKey == "codex" || candID == "codex"):
				matchesPrimary = true
			case primaryLimitID == "" && candID == "" && strings.TrimSpace(derefString(cand.LimitName)) == "" &&
				strings.TrimSpace(derefString(cand.NormalModelSlug)) == "" && codexSnapshotsEqualWindows(primarySnap, cand):
				matchesPrimary = true
			}
			if matchesPrimary {
				dedupKeys[k] = true
				primarySnap = fillMissingCodexSnapshotFields(primarySnap, cand)
			}
		}
	}

	if primarySnap != nil {
		entry.Windows = append(entry.Windows, extractCodexSnapshotWindows(primarySnap, "", "", "")...)
	}

	// Append windows from any distinct extra metered buckets in deterministic sorted key order.
	for _, k := range sortedKeys {
		if dedupKeys[k] {
			continue
		}
		bucket := res.RateLimitsByLimitID[k]
		if bucket == nil {
			continue
		}
		bucketSlug := strings.TrimSpace(firstNonEmpty(derefString(bucket.LimitID), k))
		if bucketSlug == "" {
			bucketSlug = k
		}
		group := strings.TrimSpace(firstNonEmpty(
			derefString(bucket.LimitName),
			derefString(bucket.NormalModelSlug),
			bucketSlug,
		))
		groupDesc := ""
		if slug := strings.TrimSpace(derefString(bucket.NormalModelSlug)); slug != "" && !strings.EqualFold(slug, group) {
			groupDesc = slug
		}
		entry.Windows = append(entry.Windows, extractCodexSnapshotWindows(bucket, bucketSlug+":", group, groupDesc)...)
	}

	// Plan badge resolution: primary snapshot -> account/read -> extra buckets.
	plan := ""
	if primarySnap != nil {
		plan = protocol.NormalizePlanLabel(derefString(primarySnap.PlanType))
	}
	if plan == "" && acct != nil {
		plan = protocol.NormalizePlanLabel(acct.PlanType)
	}
	if plan == "" {
		for _, k := range sortedKeys {
			if b := res.RateLimitsByLimitID[k]; b != nil {
				if p := protocol.NormalizePlanLabel(derefString(b.PlanType)); p != "" {
					plan = p
					break
				}
			}
		}
	}
	entry.Plan = plan

	// Credits balance / unlimited resolution.
	var credits *codexCreditsSnapshot
	if primarySnap != nil && primarySnap.Credits != nil {
		credits = primarySnap.Credits
	} else {
		for _, k := range sortedKeys {
			if b := res.RateLimitsByLimitID[k]; b != nil && b.Credits != nil {
				credits = b.Credits
				break
			}
		}
	}
	if credits != nil {
		entry.CreditsUnlimited, entry.CreditsBalance = formatCodexCredits(credits)
	}

	if res.RateLimitResetCredits != nil && res.RateLimitResetCredits.AvailableCount > 0 {
		entry.ResetCreditsAvail = res.RateLimitResetCredits.AvailableCount
	}

	if res.OrdinaryUsageAllowed != nil && !*res.OrdinaryUsageAllowed {
		entry.Note = "Ordinary usage restricted"
	} else if primarySnap != nil && primarySnap.SpendControlReached != nil && *primarySnap.SpendControlReached && primarySnap.IndividualLimit == nil {
		entry.Note = "Spend control reached"
	}

	return entry
}

func extractCodexSnapshotWindows(
	snap *codexRateLimitSnapshot,
	idPrefix string,
	group string,
	groupDesc string,
) []protocol.UsageQuotaWindow {
	if snap == nil {
		return nil
	}
	var out []protocol.UsageQuotaWindow
	if snap.Primary != nil {
		out = append(out, buildCodexRollingWindow(idPrefix+"primary", "Primary", group, groupDesc, snap.Primary))
	}
	if snap.Secondary != nil {
		out = append(out, buildCodexRollingWindow(idPrefix+"secondary", "Secondary", group, groupDesc, snap.Secondary))
	}
	if snap.IndividualLimit != nil {
		spendReached := snap.SpendControlReached != nil && *snap.SpendControlReached
		out = append(out, buildCodexSpendWindow(idPrefix+"spend", group, groupDesc, snap.IndividualLimit, spendReached))
	}
	return out
}

func buildCodexRollingWindow(
	id string,
	fallbackLabel string,
	group string,
	groupDesc string,
	w *codexRateLimitWindow,
) protocol.UsageQuotaWindow {
	var durMins int64
	if w.WindowDurationMins != nil && *w.WindowDurationMins > 0 {
		durMins = *w.WindowDurationMins
	}
	label, kind := formatCodexWindowDuration(durMins, fallbackLabel)
	used := protocol.ClampPercent(w.UsedPercent)
	rem := protocol.ClampPercent(100 - used)

	var resetsAt *time.Time
	if w.ResetsAt != nil && *w.ResetsAt > 0 {
		t := time.Unix(*w.ResetsAt, 0).UTC()
		resetsAt = &t
	}

	return protocol.UsageQuotaWindow{
		ID:               id,
		Group:            group,
		GroupDescription: groupDesc,
		Label:            label,
		WindowKind:       kind,
		DurationMinutes:  durMins,
		UsedPercent:      used,
		RemainingPercent: rem,
		HasPercent:       true,
		ResetsAt:         resetsAt,
		Status:           protocol.ComputeQuotaWindowStatus(used, true, nil),
	}
}

func buildCodexSpendWindow(
	id string,
	group string,
	groupDesc string,
	il *codexIndividualLimit,
	spendControlReached bool,
) protocol.UsageQuotaWindow {
	remPct := protocol.ClampPercent(il.RemainingPercent)
	usedPct := protocol.ClampPercent(100 - remPct)

	usedRaw := strings.TrimSpace(string(il.Used))
	limitRaw := strings.TrimSpace(string(il.Limit))

	var (
		amtUsed  *float64
		amtLimit *float64
		amtRem   *float64
		unit     string
	)
	usedVal, usedUnit, usedOK := parseSpendAmount(usedRaw)
	limitVal, limitUnit, limitOK := parseSpendAmount(limitRaw)
	if usedOK {
		v := usedVal
		amtUsed = &v
	}
	if limitOK {
		v := limitVal
		amtLimit = &v
	}
	if usedOK && limitOK {
		r := math.Max(0, math.Round((limitVal-usedVal)*100)/100)
		amtRem = &r
	}
	unit = firstNonEmpty(usedUnit, limitUnit)

	displayText := ""
	switch {
	case usedRaw != "" && limitRaw != "":
		displayText = usedRaw + " / " + limitRaw
	case limitRaw != "":
		displayText = limitRaw
	case usedRaw != "":
		displayText = usedRaw
	}

	var resetsAt *time.Time
	if il.ResetsAt != nil && *il.ResetsAt > 0 {
		t := time.Unix(*il.ResetsAt, 0).UTC()
		resetsAt = &t
	}

	note := ""
	if spendControlReached {
		note = "Spend control reached"
	}

	return protocol.UsageQuotaWindow{
		ID:               id,
		Group:            group,
		GroupDescription: groupDesc,
		Label:            "Spending limit",
		WindowKind:       protocol.QuotaWindowKindSpend,
		UsedPercent:      usedPct,
		RemainingPercent: remPct,
		HasPercent:       true,
		AmountUsed:       amtUsed,
		AmountLimit:      amtLimit,
		AmountRemaining:  amtRem,
		Unit:             unit,
		DisplayText:      displayText,
		ResetsAt:         resetsAt,
		Status:           protocol.ComputeQuotaWindowStatus(usedPct, true, nil),
		Note:             note,
	}
}

func formatCodexWindowDuration(mins int64, fallbackLabel string) (label string, kind string) {
	switch mins {
	case 300:
		return "5h", protocol.QuotaWindowKind5H
	case 10080:
		return "7d", protocol.QuotaWindowKindWeekly
	case 43200:
		return "30d", protocol.QuotaWindowKindMonthly
	}
	if mins <= 0 {
		return fallbackLabel, protocol.QuotaWindowKindCustom
	}
	if mins >= 2880 && mins%1440 == 0 {
		return fmt.Sprintf("%dd", mins/1440), protocol.QuotaWindowKindCustom
	}
	if mins >= 60 && mins%60 == 0 {
		return fmt.Sprintf("%dh", mins/60), protocol.QuotaWindowKindCustom
	}
	if mins > 1440 {
		days := mins / 1440
		hours := (mins % 1440) / 60
		if hours > 0 {
			return fmt.Sprintf("%dd %dh", days, hours), protocol.QuotaWindowKindCustom
		}
		return fmt.Sprintf("%dd", days), protocol.QuotaWindowKindCustom
	}
	if mins > 60 {
		return fmt.Sprintf("%dh %dm", mins/60, mins%60), protocol.QuotaWindowKindCustom
	}
	return fmt.Sprintf("%dm", mins), protocol.QuotaWindowKindCustom
}

func formatCodexAccountLabel(acct *codexAccount) string {
	if acct == nil {
		return ""
	}
	rawEmail := strings.TrimSpace(derefString(acct.Email))
	rawWorkspace := strings.TrimSpace(derefString(acct.WorkspaceName))

	maskedEmail := ""
	if rawEmail != "" {
		maskedEmail = protocol.MaskAccountLabel(rawEmail)
	}

	wsLabel := ""
	if rawWorkspace != "" && !strings.EqualFold(rawWorkspace, rawEmail) {
		if strings.Contains(rawWorkspace, "@") {
			wsLabel = protocol.MaskAccountLabel(rawWorkspace)
		} else {
			wsLabel = rawWorkspace
		}
	}

	switch {
	case maskedEmail != "" && wsLabel != "" && !strings.EqualFold(maskedEmail, wsLabel):
		return maskedEmail + " · " + wsLabel
	case maskedEmail != "":
		return maskedEmail
	default:
		return wsLabel
	}
}

func formatCodexCredits(credits *codexCreditsSnapshot) (unlimited bool, balance string) {
	if credits == nil {
		return false, ""
	}
	if credits.Unlimited {
		return true, "Unlimited"
	}
	if !credits.HasCredits || credits.Balance == nil {
		return false, ""
	}
	raw := strings.TrimSpace(string(*credits.Balance))
	if raw == "" {
		return false, ""
	}
	val, unit, ok := parseSpendAmount(raw)
	if !ok || val <= 0 {
		return false, ""
	}
	if unit == "usd" && strings.HasPrefix(raw, "$") {
		return false, raw
	}
	formatted := formatCompactDecimal(val)
	if val == 1 {
		return false, formatted + " credit"
	}
	return false, formatted + " credits"
}

func parseSpendAmount(raw string) (val float64, unit string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, "", false
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(s, "$"):
		unit = "usd"
		s = strings.TrimSpace(s[1:])
	case strings.HasSuffix(lower, " usd"):
		unit = "usd"
		s = strings.TrimSpace(s[:len(s)-4])
	case strings.HasPrefix(lower, "usd "):
		unit = "usd"
		s = strings.TrimSpace(s[4:])
	}
	s = strings.ReplaceAll(s, ",", "")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, "", false
	}
	return v, unit, true
}

func formatCompactDecimal(v float64) string {
	rounded := math.Round(v*100) / 100
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

func normalizeLimitID(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptrString(s string) *string {
	cp := s
	return &cp
}

func codexSnapshotsEqualWindows(a, b *codexRateLimitSnapshot) bool {
	if a == nil || b == nil {
		return false
	}
	if a.Primary == nil && a.Secondary == nil && b.Primary == nil && b.Secondary == nil {
		return false
	}
	return codexWindowsEqual(a.Primary, b.Primary) && codexWindowsEqual(a.Secondary, b.Secondary)
}

func codexWindowsEqual(a, b *codexRateLimitWindow) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if protocol.ClampPercent(a.UsedPercent) != protocol.ClampPercent(b.UsedPercent) {
		return false
	}
	if !int64PtrEqual(a.WindowDurationMins, b.WindowDurationMins) {
		return false
	}
	return int64PtrEqual(a.ResetsAt, b.ResetsAt)
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// fillMissingCodexSnapshotFields supplements primary with any fields omitted on primary
// that are present on fallback (without overwriting existing primary values).
func fillMissingCodexSnapshotFields(primary, fallback *codexRateLimitSnapshot) *codexRateLimitSnapshot {
	out := cloneCodexRateLimitSnapshot(primary)
	if out == nil {
		return cloneCodexRateLimitSnapshot(fallback)
	}
	if fallback == nil {
		return out
	}
	if strings.TrimSpace(derefString(out.LimitID)) == "" && strings.TrimSpace(derefString(fallback.LimitID)) != "" {
		out.LimitID = ptrString(strings.TrimSpace(*fallback.LimitID))
	}
	if strings.TrimSpace(derefString(out.LimitName)) == "" && strings.TrimSpace(derefString(fallback.LimitName)) != "" {
		out.LimitName = ptrString(strings.TrimSpace(*fallback.LimitName))
	}
	if strings.TrimSpace(derefString(out.NormalModelSlug)) == "" && strings.TrimSpace(derefString(fallback.NormalModelSlug)) != "" {
		out.NormalModelSlug = ptrString(strings.TrimSpace(*fallback.NormalModelSlug))
	}
	if protocol.NormalizePlanLabel(derefString(out.PlanType)) == "" && strings.TrimSpace(derefString(fallback.PlanType)) != "" {
		out.PlanType = ptrString(strings.TrimSpace(*fallback.PlanType))
	}
	if out.Primary == nil && fallback.Primary != nil {
		out.Primary = cloneCodexRateLimitWindow(fallback.Primary)
	}
	if out.Secondary == nil && fallback.Secondary != nil {
		out.Secondary = cloneCodexRateLimitWindow(fallback.Secondary)
	}
	if out.Credits == nil && fallback.Credits != nil {
		out.Credits = cloneCodexCreditsSnapshot(fallback.Credits)
	}
	if out.IndividualLimit == nil && fallback.IndividualLimit != nil {
		out.IndividualLimit = cloneCodexIndividualLimit(fallback.IndividualLimit)
	}
	if out.SpendControlReached == nil && fallback.SpendControlReached != nil {
		v := *fallback.SpendControlReached
		out.SpendControlReached = &v
	}
	if strings.TrimSpace(derefString(out.RateLimitReachedType)) == "" && strings.TrimSpace(derefString(fallback.RateLimitReachedType)) != "" {
		out.RateLimitReachedType = ptrString(strings.TrimSpace(*fallback.RateLimitReachedType))
	}
	return out
}

// mergeCodexRateLimitSnapshot merges non-nil fields from a sparse `account/rateLimits/updated`
// notification into prev while preserving previously observed metadata (planType, credits,
// primary/secondary windows, individualLimit) when omitted.
func mergeCodexRateLimitSnapshot(prev, next *codexRateLimitSnapshot) *codexRateLimitSnapshot {
	out := cloneCodexRateLimitSnapshot(prev)
	if out == nil {
		out = &codexRateLimitSnapshot{}
	}
	if next == nil {
		return out
	}
	if s := strings.TrimSpace(derefString(next.LimitID)); s != "" {
		out.LimitID = ptrString(s)
	}
	if s := strings.TrimSpace(derefString(next.LimitName)); s != "" {
		out.LimitName = ptrString(s)
	}
	if s := strings.TrimSpace(derefString(next.NormalModelSlug)); s != "" {
		out.NormalModelSlug = ptrString(s)
	}
	if s := strings.TrimSpace(derefString(next.PlanType)); s != "" {
		if !strings.EqualFold(s, "unknown") || strings.TrimSpace(derefString(out.PlanType)) == "" {
			out.PlanType = ptrString(s)
		}
	}
	if next.Primary != nil {
		out.Primary = mergeCodexRateLimitWindow(out.Primary, next.Primary)
	}
	if next.Secondary != nil {
		out.Secondary = mergeCodexRateLimitWindow(out.Secondary, next.Secondary)
	}
	if next.Credits != nil {
		out.Credits = mergeCodexCreditsSnapshot(out.Credits, next.Credits)
	}
	if next.IndividualLimit != nil {
		out.IndividualLimit = mergeCodexIndividualLimit(out.IndividualLimit, next.IndividualLimit)
	}
	if s := strings.TrimSpace(derefString(next.RateLimitReachedType)); s != "" {
		out.RateLimitReachedType = ptrString(s)
	}
	if next.SpendControlReached != nil {
		v := *next.SpendControlReached
		out.SpendControlReached = &v
	}
	return out
}

func mergeCodexRateLimitWindow(prev, next *codexRateLimitWindow) *codexRateLimitWindow {
	if next == nil {
		return cloneCodexRateLimitWindow(prev)
	}
	out := &codexRateLimitWindow{
		UsedPercent: next.UsedPercent,
	}
	if next.WindowDurationMins != nil {
		v := *next.WindowDurationMins
		out.WindowDurationMins = &v
	} else if prev != nil && prev.WindowDurationMins != nil {
		v := *prev.WindowDurationMins
		out.WindowDurationMins = &v
	}
	if next.ResetsAt != nil {
		v := *next.ResetsAt
		out.ResetsAt = &v
	} else if prev != nil && prev.ResetsAt != nil {
		v := *prev.ResetsAt
		out.ResetsAt = &v
	}
	return out
}

func mergeCodexCreditsSnapshot(prev, next *codexCreditsSnapshot) *codexCreditsSnapshot {
	if next == nil {
		return cloneCodexCreditsSnapshot(prev)
	}
	out := cloneCodexCreditsSnapshot(next)
	if out.HasCredits && out.Balance == nil && prev != nil && prev.Balance != nil {
		b := *prev.Balance
		out.Balance = &b
	}
	return out
}

func mergeCodexIndividualLimit(prev, next *codexIndividualLimit) *codexIndividualLimit {
	if next == nil {
		return cloneCodexIndividualLimit(prev)
	}
	out := cloneCodexIndividualLimit(next)
	if strings.TrimSpace(string(out.Limit)) == "" && prev != nil {
		out.Limit = prev.Limit
	}
	if out.ResetsAt == nil && prev != nil && prev.ResetsAt != nil {
		v := *prev.ResetsAt
		out.ResetsAt = &v
	}
	return out
}

func cloneCodexRateLimitSnapshot(in *codexRateLimitSnapshot) *codexRateLimitSnapshot {
	if in == nil {
		return nil
	}
	cp := &codexRateLimitSnapshot{
		Primary:         cloneCodexRateLimitWindow(in.Primary),
		Secondary:       cloneCodexRateLimitWindow(in.Secondary),
		Credits:         cloneCodexCreditsSnapshot(in.Credits),
		IndividualLimit: cloneCodexIndividualLimit(in.IndividualLimit),
	}
	if in.LimitID != nil {
		cp.LimitID = ptrString(*in.LimitID)
	}
	if in.LimitName != nil {
		cp.LimitName = ptrString(*in.LimitName)
	}
	if in.NormalModelSlug != nil {
		cp.NormalModelSlug = ptrString(*in.NormalModelSlug)
	}
	if in.PlanType != nil {
		cp.PlanType = ptrString(*in.PlanType)
	}
	if in.RateLimitReachedType != nil {
		cp.RateLimitReachedType = ptrString(*in.RateLimitReachedType)
	}
	if in.SpendControlReached != nil {
		v := *in.SpendControlReached
		cp.SpendControlReached = &v
	}
	return cp
}

func cloneCodexRateLimitWindow(in *codexRateLimitWindow) *codexRateLimitWindow {
	if in == nil {
		return nil
	}
	cp := &codexRateLimitWindow{
		UsedPercent: in.UsedPercent,
	}
	if in.WindowDurationMins != nil {
		v := *in.WindowDurationMins
		cp.WindowDurationMins = &v
	}
	if in.ResetsAt != nil {
		v := *in.ResetsAt
		cp.ResetsAt = &v
	}
	return cp
}

func cloneCodexCreditsSnapshot(in *codexCreditsSnapshot) *codexCreditsSnapshot {
	if in == nil {
		return nil
	}
	cp := &codexCreditsSnapshot{
		HasCredits: in.HasCredits,
		Unlimited:  in.Unlimited,
	}
	if in.Balance != nil {
		b := *in.Balance
		cp.Balance = &b
	}
	return cp
}

func cloneCodexIndividualLimit(in *codexIndividualLimit) *codexIndividualLimit {
	if in == nil {
		return nil
	}
	cp := &codexIndividualLimit{
		Limit:            in.Limit,
		Used:             in.Used,
		RemainingPercent: in.RemainingPercent,
	}
	if in.ResetsAt != nil {
		v := *in.ResetsAt
		cp.ResetsAt = &v
	}
	return cp
}

func cloneCodexAccount(in *codexAccount) *codexAccount {
	if in == nil {
		return nil
	}
	cp := &codexAccount{
		Type:     in.Type,
		PlanType: in.PlanType,
	}
	if in.Email != nil {
		cp.Email = ptrString(*in.Email)
	}
	if in.WorkspaceName != nil {
		cp.WorkspaceName = ptrString(*in.WorkspaceName)
	}
	return cp
}
