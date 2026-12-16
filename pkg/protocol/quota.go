package protocol

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

// Canonical subscription quota entry status values returned by `usage.quotas`.
const (
	QuotaStatusReady        = "ready"
	QuotaStatusLoading      = "loading"
	QuotaStatusStale        = "stale"
	QuotaStatusAuthRequired = "auth_required"
	QuotaStatusUnsupported  = "unsupported"
	QuotaStatusUnavailable  = "unavailable"
	QuotaStatusError        = "error"
)

// Canonical per-window quota health status values.
const (
	QuotaWindowOK           = "ok"
	QuotaWindowWarning      = "warning"
	QuotaWindowExhausted    = "exhausted"
	QuotaWindowResetPending = "reset_pending"
	QuotaWindowUnknown      = "unknown"
)

// Canonical quota data source labels (all strictly read-only, zero direct OAuth login/refresh calls).
const (
	QuotaSourceCodexRPC    = "codex_rpc"
	QuotaSourceCodexLive   = "codex_live"
	QuotaSourceAgyCLI      = "agy_cli"
	QuotaSourceOMPCLI      = "omp_cli"
	QuotaSourceDroidLimits = "droid_limits"
	QuotaSourceNone        = "none"
)

// Canonical quota window kind identifiers.
const (
	QuotaWindowKind5H      = "5h"
	QuotaWindowKindWeekly  = "weekly"
	QuotaWindowKindMonthly = "monthly"
	QuotaWindowKindSpend   = "spend"
	QuotaWindowKindCustom  = "custom"
)

// UsageQuotasParams configures a `usage.quotas` RPC query.
// Subscription quotas are queried exclusively through installed harness CLIs/RPCs
// using the user's existing harness-side login; Skein never implements login or
// calls provider OAuth endpoints directly.
type UsageQuotasParams struct {
	Harness      HarnessKind `json:"harness,omitempty"`
	ForceRefresh bool        `json:"force_refresh,omitempty"`
}

// UsageQuotaWindow represents one rolling quota window, model-group bucket, or spend limit.
type UsageQuotaWindow struct {
	ID               string     `json:"id"`
	Group            string     `json:"group,omitempty"`
	GroupDescription string     `json:"group_description,omitempty"`
	Label            string     `json:"label"`
	WindowKind       string     `json:"window_kind,omitempty"`
	DurationMinutes  int64      `json:"duration_minutes,omitempty"`
	UsedPercent      float64    `json:"used_percent"`
	RemainingPercent float64    `json:"remaining_percent"`
	HasPercent       bool       `json:"has_percent"`
	Unlimited        bool       `json:"unlimited,omitempty"`
	AmountUsed       *float64   `json:"amount_used,omitempty"`
	AmountLimit      *float64   `json:"amount_limit,omitempty"`
	AmountRemaining  *float64   `json:"amount_remaining,omitempty"`
	Unit             string     `json:"unit,omitempty"`
	DisplayText      string     `json:"display_text,omitempty"`
	ResetsAt         *time.Time `json:"resets_at,omitempty"`
	// NotReadSince is set when a cached reading's reset timestamp has passed without
	// a fresh probe since then. UI surfaces must show a "reset · refresh to update"
	// indicator instead of fabricating 100% remaining quota.
	NotReadSince *time.Time `json:"not_read_since,omitempty"`
	Status       string     `json:"status,omitempty"`
	Note         string     `json:"note,omitempty"`
}

// UsageQuotaEntry represents one subscription quota card for a harness (or an
// authenticated upstream provider account reported by OMP).
type UsageQuotaEntry struct {
	ID                string             `json:"id"`
	HostID            string             `json:"host_id,omitempty"`
	HostName          string             `json:"host_name,omitempty"`
	Harness           HarnessKind        `json:"harness"`
	Provider          string             `json:"provider,omitempty"`
	DisplayName       string             `json:"display_name"`
	Brand             BrandID            `json:"brand,omitempty"`
	AccountLabel      string             `json:"account_label,omitempty"`
	Plan              string             `json:"plan,omitempty"`
	Status            string             `json:"status"`
	Refreshing        bool               `json:"refreshing,omitempty"`
	Source            string             `json:"source,omitempty"`
	Windows           []UsageQuotaWindow `json:"windows"`
	CreditsBalance    string             `json:"credits_balance,omitempty"`
	CreditsUnlimited  bool               `json:"credits_unlimited,omitempty"`
	ResetCreditsAvail int64              `json:"reset_credits_available,omitempty"`
	Note              string             `json:"note,omitempty"`
	Error             string             `json:"error,omitempty"`
	ReadError         string             `json:"read_error,omitempty"`
	FetchedAt         *time.Time         `json:"fetched_at,omitempty"`
	Stale             bool               `json:"stale,omitempty"`
}

// UsageQuotasResult is returned by `usage.quotas` and merged across hosts by Layer 1 helpers.
type UsageQuotasResult struct {
	HostID      string            `json:"host_id,omitempty"`
	Entries     []UsageQuotaEntry `json:"entries"`
	Refreshing  bool              `json:"refreshing,omitempty"`
	GeneratedAt time.Time         `json:"generated_at"`
}

// UsageQuotasUpdatedPayload is pushed via `usage.quotas_updated` when background quota
// probes finish or an active harness session pushes live rate-limit updates.
type UsageQuotasUpdatedPayload struct {
	HostID      string            `json:"host_id,omitempty"`
	Entries     []UsageQuotaEntry `json:"entries"`
	Refreshing  bool              `json:"refreshing,omitempty"`
	GeneratedAt time.Time         `json:"generated_at"`
}

// MaskAccountLabel masks an email address or account identifier so raw PII does not
// leave skeind or appear in screenshots (e.g. "alice.smith@gmail.com" -> "a***@gmail.com").
// Already-masked strings (containing "*") are preserved cleanly.
func MaskAccountLabel(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "*") {
		return trimmed
	}
	if at := strings.IndexByte(trimmed, '@'); at > 0 && at < len(trimmed)-1 {
		local := trimmed[:at]
		domain := trimmed[at+1:]
		r, _ := utf8.DecodeRuneInString(local)
		if r == utf8.RuneError {
			return "***@" + domain
		}
		return string(r) + "***@" + domain
	}
	runes := []rune(trimmed)
	if len(runes) <= 3 {
		return string(runes[:1]) + "***"
	}
	if len(runes) <= 8 {
		return string(runes[:2]) + "***"
	}
	return string(runes[:2]) + "***" + string(runes[len(runes)-2:])
}

// ClampPercent clamps a percentage into [0, 100], converting NaN/Inf to 0.
func ClampPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return math.Round(v*10) / 10
}

// ComputeQuotaWindowStatus derives the canonical health status for a quota window.
func ComputeQuotaWindowStatus(usedPercent float64, hasPercent bool, notReadSince *time.Time) string {
	if notReadSince != nil && !notReadSince.IsZero() {
		return QuotaWindowResetPending
	}
	if !hasPercent || math.IsNaN(usedPercent) || math.IsInf(usedPercent, 0) {
		return QuotaWindowUnknown
	}
	if usedPercent >= 100 {
		return QuotaWindowExhausted
	}
	if usedPercent >= 80 {
		return QuotaWindowWarning
	}
	return QuotaWindowOK
}

// ApplyElapsedQuotaResets returns a copy of windows adjusted for wall-clock time `now`.
// Any window whose reset time has passed since `fetchedAt` (or when `fetchedAt` is nil)
// is marked with NotReadSince and status "reset_pending" instead of fabricating 100% left.
func ApplyElapsedQuotaResets(windows []UsageQuotaWindow, fetchedAt *time.Time, now time.Time) []UsageQuotaWindow {
	if len(windows) == 0 {
		return []UsageQuotaWindow{}
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	out := CloneUsageQuotaWindows(windows)
	for i := range out {
		w := &out[i]
		if w.ResetsAt != nil && !w.ResetsAt.IsZero() && !now.Before(w.ResetsAt.UTC()) {
			if fetchedAt == nil || fetchedAt.IsZero() || w.ResetsAt.UTC().After(fetchedAt.UTC()) {
				rs := w.ResetsAt.UTC()
				w.NotReadSince = &rs
				w.ResetsAt = nil
				w.HasPercent = false
				w.UsedPercent = 0
				w.RemainingPercent = 0
				w.Status = QuotaWindowResetPending
			} else {
				w.ResetsAt = nil
			}
		} else if w.Status == "" {
			w.Status = ComputeQuotaWindowStatus(w.UsedPercent, w.HasPercent, w.NotReadSince)
		}
	}
	return out
}

// NormalizePlanLabel converts raw upstream plan slugs (e.g. "plus", "promax",
// "self_serve_business_usage_based") into concise display badges.
func NormalizePlanLabel(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	switch strings.ToLower(trimmed) {
	case "free":
		return "Free"
	case "go":
		return "Go"
	case "plus":
		return "Plus"
	case "pro":
		return "Pro"
	case "prolite", "pro_lite", "pro-lite":
		return "Pro Lite"
	case "promax", "pro_max", "pro-max":
		return "Pro Max"
	case "max":
		return "Max"
	case "ultra":
		return "Ultra"
	case "team":
		return "Team"
	case "business", "self_serve_business_prolite", "self_serve_business_usage_based":
		return "Business"
	case "enterprise", "ent26", "enterprise_cbp_automation", "enterprise_cbp_usage_based":
		return "Enterprise"
	case "edu":
		return "Edu"
	case "edu_plus":
		return "Edu Plus"
	case "edu_pro":
		return "Edu Pro"
	case "sci":
		return "Science"
	case "sci_plus":
		return "Science Plus"
	case "unknown":
		return ""
	default:
		parts := strings.FieldsFunc(trimmed, func(r rune) bool {
			return r == '_' || r == '-' || r == ' '
		})
		for i, p := range parts {
			if len(p) > 0 {
				parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
			}
		}
		return strings.Join(parts, " ")
	}
}

// CloneUsageQuotaWindows returns a deep copy of windows (always non-nil when input is non-nil).
func CloneUsageQuotaWindows(windows []UsageQuotaWindow) []UsageQuotaWindow {
	if windows == nil {
		return nil
	}
	out := make([]UsageQuotaWindow, len(windows))
	for i, w := range windows {
		cp := w
		if w.AmountUsed != nil {
			v := *w.AmountUsed
			cp.AmountUsed = &v
		}
		if w.AmountLimit != nil {
			v := *w.AmountLimit
			cp.AmountLimit = &v
		}
		if w.AmountRemaining != nil {
			v := *w.AmountRemaining
			cp.AmountRemaining = &v
		}
		if w.ResetsAt != nil {
			t := w.ResetsAt.UTC()
			cp.ResetsAt = &t
		}
		if w.NotReadSince != nil {
			t := w.NotReadSince.UTC()
			cp.NotReadSince = &t
		}
		out[i] = cp
	}
	return out
}

// CloneUsageQuotaEntries returns a deep copy of entries.
func CloneUsageQuotaEntries(entries []UsageQuotaEntry) []UsageQuotaEntry {
	if entries == nil {
		return nil
	}
	out := make([]UsageQuotaEntry, len(entries))
	for i, e := range entries {
		cp := e
		if e.Windows != nil {
			cp.Windows = CloneUsageQuotaWindows(e.Windows)
		} else {
			cp.Windows = []UsageQuotaWindow{}
		}
		if e.FetchedAt != nil {
			t := e.FetchedAt.UTC()
			cp.FetchedAt = &t
		}
		out[i] = cp
	}
	return out
}

// CloneUsageQuotasResult returns a deep copy of res (or nil when res is nil).
func CloneUsageQuotasResult(res *UsageQuotasResult) *UsageQuotasResult {
	if res == nil {
		return nil
	}
	cp := *res
	if res.Entries != nil {
		cp.Entries = CloneUsageQuotaEntries(res.Entries)
	} else {
		cp.Entries = []UsageQuotaEntry{}
	}
	return &cp
}
