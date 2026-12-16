package codex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func quotaTestExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return exe
}

type quotaTestSink struct {
	mu     sync.Mutex
	doneCh chan struct{}
	once   sync.Once
}

func newQuotaTestSink() *quotaTestSink {
	return &quotaTestSink{doneCh: make(chan struct{})}
}

func (s *quotaTestSink) Emit(_ context.Context, typ protocol.EventType, _ string, _ any) error {
	if typ == protocol.EventTurnCompleted {
		s.once.Do(func() { close(s.doneCh) })
	}
	return nil
}

func TestParseCodexQuotaPlusProAndCredits(t *testing.T) {
	rawAcct := `{
		"account": {
			"type": "chatgpt",
			"email": "alice.smith@example.com",
			"planType": "plus"
		},
		"requiresOpenaiAuth": true,
		"userId": "u-1"
	}`
	rawLimits := `{
		"accountId": "acct-1",
		"ordinaryUsageAllowed": true,
		"rateLimits": {
			"limitId": "codex",
			"planType": "promax",
			"primary": {
				"usedPercent": 33.4,
				"windowDurationMins": 300,
				"resetsAt": 1797400000
			},
			"secondary": {
				"usedPercent": 100,
				"windowDurationMins": 10080,
				"resetsAt": 1797900000
			},
			"credits": {
				"hasCredits": true,
				"unlimited": false,
				"balance": "125.00"
			}
		},
		"rateLimitResetCredits": {
			"availableCount": 3,
			"credits": [{}]
		}
	}`

	var acctRes codexAccountReadResult
	if err := json.Unmarshal([]byte(rawAcct), &acctRes); err != nil {
		t.Fatalf("unmarshal account: %v", err)
	}
	var limitsRes codexAccountRateLimitsResult
	if err := json.Unmarshal([]byte(rawLimits), &limitsRes); err != nil {
		t.Fatalf("unmarshal rateLimits: %v", err)
	}

	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	entry := buildCodexQuotaEntry(acctRes.Account, &limitsRes, protocol.QuotaSourceCodexRPC, now)

	if entry.ID != "codex" || entry.Harness != protocol.HarnessCodex || entry.Provider != "openai" ||
		entry.DisplayName != "Codex CLI" || entry.Brand != protocol.BrandCodex {
		t.Fatalf("unexpected entry identity: %+v", entry)
	}
	if entry.Source != protocol.QuotaSourceCodexRPC || entry.Status != protocol.QuotaStatusReady {
		t.Fatalf("unexpected source/status: %q / %q", entry.Source, entry.Status)
	}
	if entry.AccountLabel != "a***@example.com" || strings.Contains(entry.AccountLabel, "alice") {
		t.Fatalf("expected masked email without raw PII, got %q", entry.AccountLabel)
	}
	if entry.Plan != "Pro Max" {
		t.Fatalf("expected plan Pro Max from rateLimits.planType, got %q", entry.Plan)
	}
	if entry.CreditsUnlimited || entry.CreditsBalance != "125 credits" {
		t.Fatalf("expected CreditsBalance='125 credits', got unlimited=%v balance=%q", entry.CreditsUnlimited, entry.CreditsBalance)
	}
	if entry.ResetCreditsAvail != 3 {
		t.Fatalf("expected ResetCreditsAvail=3, got %d", entry.ResetCreditsAvail)
	}
	if entry.FetchedAt == nil || !entry.FetchedAt.Equal(now) {
		t.Fatalf("unexpected FetchedAt: %v", entry.FetchedAt)
	}

	if len(entry.Windows) != 2 {
		t.Fatalf("expected 2 windows, got %d: %+v", len(entry.Windows), entry.Windows)
	}
	w0 := entry.Windows[0]
	if w0.ID != "primary" || w0.Label != "5h" || w0.WindowKind != protocol.QuotaWindowKind5H || w0.DurationMinutes != 300 {
		t.Fatalf("unexpected primary window metadata: %+v", w0)
	}
	if !w0.HasPercent || w0.UsedPercent != 33.4 || w0.RemainingPercent != 66.6 || w0.Status != protocol.QuotaWindowOK {
		t.Fatalf("unexpected primary window metrics: %+v", w0)
	}
	if w0.ResetsAt == nil || w0.ResetsAt.Unix() != 1797400000 || w0.ResetsAt.Location() != time.UTC {
		t.Fatalf("unexpected primary resetsAt: %v", w0.ResetsAt)
	}

	w1 := entry.Windows[1]
	if w1.ID != "secondary" || w1.Label != "7d" || w1.WindowKind != protocol.QuotaWindowKindWeekly || w1.DurationMinutes != 10080 {
		t.Fatalf("unexpected secondary window metadata: %+v", w1)
	}
	if w1.UsedPercent != 100 || w1.RemainingPercent != 0 || w1.Status != protocol.QuotaWindowExhausted {
		t.Fatalf("unexpected secondary window metrics: %+v", w1)
	}

	// Unlimited credits formatting & zero credits suppression.
	unlim, bal := formatCodexCredits(&codexCreditsSnapshot{HasCredits: true, Unlimited: true})
	if !unlim || bal != "Unlimited" {
		t.Fatalf("expected unlimited='Unlimited', got %v / %q", unlim, bal)
	}
	zeroBal := codexFlexString("0.00")
	unlim, bal = formatCodexCredits(&codexCreditsSnapshot{HasCredits: true, Unlimited: false, Balance: &zeroBal})
	if unlim || bal != "" {
		t.Fatalf("expected zero balance suppressed, got %v / %q", unlim, bal)
	}
}

func TestParseCodexQuotaTeamEnterpriseSpendControlAndAccountMasking(t *testing.T) {
	rawAcct := `{
		"account": {
			"type": "chatgpt",
			"email": "bob.jones@acme.io",
			"planType": "enterprise_cbp_usage_based",
			"workspaceName": "Acme Engineering"
		}
	}`
	rawLimits := `{
		"rateLimits": {
			"limitId": "codex",
			"planType": "enterprise_cbp_usage_based",
			"primary": {
				"usedPercent": 80,
				"windowDurationMins": 43200,
				"resetsAt": 1798000000
			},
			"individualLimit": {
				"limit": "$100.00",
				"used": "$42.50",
				"remainingPercent": 57.5,
				"resetsAt": 1799000000
			},
			"spendControlReached": true
		}
	}`

	var acctRes codexAccountReadResult
	if err := json.Unmarshal([]byte(rawAcct), &acctRes); err != nil {
		t.Fatalf("unmarshal account: %v", err)
	}
	var limitsRes codexAccountRateLimitsResult
	if err := json.Unmarshal([]byte(rawLimits), &limitsRes); err != nil {
		t.Fatalf("unmarshal rateLimits: %v", err)
	}

	entry := buildCodexQuotaEntry(acctRes.Account, &limitsRes, protocol.QuotaSourceCodexRPC, time.Now().UTC())
	if entry.Plan != "Enterprise" {
		t.Fatalf("expected Plan='Enterprise', got %q", entry.Plan)
	}
	if entry.AccountLabel != "b***@acme.io · Acme Engineering" || strings.Contains(entry.AccountLabel, "bob.jones") {
		t.Fatalf("unexpected masked workspace AccountLabel: %q", entry.AccountLabel)
	}
	if len(entry.Windows) != 2 {
		t.Fatalf("expected 2 windows (monthly + spend), got %d: %+v", len(entry.Windows), entry.Windows)
	}
	monthly := entry.Windows[0]
	if monthly.Label != "30d" || monthly.WindowKind != protocol.QuotaWindowKindMonthly || monthly.Status != protocol.QuotaWindowWarning {
		t.Fatalf("unexpected monthly window: %+v", monthly)
	}

	spend := entry.Windows[1]
	if spend.ID != "spend" || spend.Label != "Spending limit" || spend.WindowKind != protocol.QuotaWindowKindSpend {
		t.Fatalf("unexpected spend window header: %+v", spend)
	}
	if !spend.HasPercent || spend.RemainingPercent != 57.5 || spend.UsedPercent != 42.5 || spend.Status != protocol.QuotaWindowOK {
		t.Fatalf("unexpected spend window percents: %+v", spend)
	}
	if spend.AmountUsed == nil || *spend.AmountUsed != 42.5 ||
		spend.AmountLimit == nil || *spend.AmountLimit != 100 ||
		spend.AmountRemaining == nil || *spend.AmountRemaining != 57.5 ||
		spend.Unit != "usd" {
		t.Fatalf("unexpected spend amounts: used=%v limit=%v rem=%v unit=%q", spend.AmountUsed, spend.AmountLimit, spend.AmountRemaining, spend.Unit)
	}
	if spend.DisplayText != "$42.50 / $100.00" {
		t.Fatalf("unexpected spend DisplayText: %q", spend.DisplayText)
	}
	if spend.ResetsAt == nil || spend.ResetsAt.Unix() != 1799000000 {
		t.Fatalf("unexpected spend ResetsAt: %v", spend.ResetsAt)
	}
	if spend.Note != "Spend control reached" {
		t.Fatalf("expected spend control note, got %q", spend.Note)
	}

	// WorkspaceName equal to email or containing '@' must never leak raw email!
	emailSameAsWS := "secret.user@corp.com"
	wsSame := "secret.user@corp.com"
	gotSame := formatCodexAccountLabel(&codexAccount{Email: &emailSameAsWS, WorkspaceName: &wsSame})
	if gotSame != "s***@corp.com" || strings.Contains(gotSame, "secret") {
		t.Fatalf("duplicate workspace email leaked or duplicated: %q", gotSame)
	}
	wsOtherEmail := "team.ops@corp.com"
	gotOtherEmail := formatCodexAccountLabel(&codexAccount{Email: &emailSameAsWS, WorkspaceName: &wsOtherEmail})
	if strings.Contains(gotOtherEmail, "team.ops") || strings.Contains(gotOtherEmail, "secret") {
		t.Fatalf("email-like workspace name leaked raw PII: %q", gotOtherEmail)
	}
}

func TestParseCodexQuotaMultiBucketDeduplicationAndCustomDurations(t *testing.T) {
	rawLimits := `{
		"rateLimits": {
			"primary": {
				"usedPercent": 20,
				"windowDurationMins": 300,
				"resetsAt": 1797400000
			},
			"secondary": {
				"usedPercent": 50,
				"windowDurationMins": 10080,
				"resetsAt": 1797900000
			}
		},
		"rateLimitsByLimitId": {
			"codex": {
				"limitId": "codex",
				"planType": "pro",
				"primary": {
					"usedPercent": 20,
					"windowDurationMins": 300,
					"resetsAt": 1797400000
				},
				"secondary": {
					"usedPercent": 50,
					"windowDurationMins": 10080,
					"resetsAt": 1797900000
				},
				"credits": {
					"hasCredits": true,
					"unlimited": true
				}
			},
			"codex_spark": {
				"limitId": "codex_spark",
				"limitName": "GPT-5.3-Codex-Spark",
				"normalModelSlug": "gpt-5.3-codex-spark",
				"primary": {
					"usedPercent": 15,
					"windowDurationMins": 1440,
					"resetsAt": 1797450000
				},
				"secondary": {
					"usedPercent": 30,
					"windowDurationMins": 20160,
					"resetsAt": 1798500000
				}
			},
			"codex_research": {
				"limitId": "codex_research",
				"limitName": "Research Tier",
				"normalModelSlug": "gpt-5.4-codex-deep",
				"primary": {
					"usedPercent": 5,
					"windowDurationMins": 45,
					"resetsAt": 1797460000
				}
			}
		}
	}`

	var limitsRes codexAccountRateLimitsResult
	if err := json.Unmarshal([]byte(rawLimits), &limitsRes); err != nil {
		t.Fatalf("unmarshal multi-bucket rateLimits: %v", err)
	}

	entry := buildCodexQuotaEntry(nil, &limitsRes, protocol.QuotaSourceCodexRPC, time.Now().UTC())

	// Must have 5 windows total: 2 from primary (deduplicated against rateLimitsByLimitId["codex"])
	// + 1 from codex_research + 2 from codex_spark (deterministic sorted key order!).
	if len(entry.Windows) != 5 {
		t.Fatalf("expected 5 deduplicated windows, got %d: %+v", len(entry.Windows), entry.Windows)
	}
	// Plan & unlimited credits from matching "codex" bucket should supplement omitted primary metadata!
	if entry.Plan != "Pro" || !entry.CreditsUnlimited || entry.CreditsBalance != "Unlimited" {
		t.Fatalf("expected Pro + Unlimited credits from matched codex bucket, got plan=%q unlim=%v bal=%q",
			entry.Plan, entry.CreditsUnlimited, entry.CreditsBalance)
	}

	// Verify primary windows have no redundant group.
	if entry.Windows[0].ID != "primary" || entry.Windows[0].Group != "" || entry.Windows[0].Label != "5h" {
		t.Fatalf("unexpected window[0]: %+v", entry.Windows[0])
	}
	if entry.Windows[1].ID != "secondary" || entry.Windows[1].Group != "" || entry.Windows[1].Label != "7d" {
		t.Fatalf("unexpected window[1]: %+v", entry.Windows[1])
	}

	// Verify extra bucket with distinct limitName vs normalModelSlug preserves GroupDescription.
	res0 := entry.Windows[2]
	if res0.ID != "codex_research:primary" || res0.Group != "Research Tier" || res0.GroupDescription != "gpt-5.4-codex-deep" ||
		res0.Label != "45m" || res0.WindowKind != protocol.QuotaWindowKindCustom || res0.DurationMinutes != 45 {
		t.Fatalf("unexpected extra bucket window[2]: %+v", res0)
	}

	// Verify extra bucket where limitName == normalModelSlug (case-insensitive) avoids redundant GroupDescription,
	// and custom durations format cleanly as "24h" and "14d".
	sp0 := entry.Windows[3]
	if sp0.ID != "codex_spark:primary" || sp0.Group != "GPT-5.3-Codex-Spark" || sp0.GroupDescription != "" ||
		sp0.Label != "24h" || sp0.WindowKind != protocol.QuotaWindowKindCustom || sp0.DurationMinutes != 1440 {
		t.Fatalf("unexpected extra bucket window[3]: %+v", sp0)
	}
	sp1 := entry.Windows[4]
	if sp1.ID != "codex_spark:secondary" || sp1.Group != "GPT-5.3-Codex-Spark" ||
		sp1.Label != "14d" || sp1.WindowKind != protocol.QuotaWindowKindCustom || sp1.DurationMinutes != 20160 {
		t.Fatalf("unexpected extra bucket window[4]: %+v", sp1)
	}

	// Verify rateLimits==nil promotes rateLimitsByLimitId["codex"] cleanly without duplication.
	limitsRes.RateLimits = nil
	entryPromoted := buildCodexQuotaEntry(nil, &limitsRes, protocol.QuotaSourceCodexRPC, time.Now().UTC())
	if len(entryPromoted.Windows) != 5 || entryPromoted.Windows[0].ID != "primary" || entryPromoted.Windows[0].Group != "" {
		t.Fatalf("expected promoted codex bucket with 5 windows, got %d: %+v", len(entryPromoted.Windows), entryPromoted.Windows)
	}
}

func TestDriverFetchQuotasEndToEndAndErrorClassifications(t *testing.T) {
	exe := quotaTestExecutable(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	drv := NewDriver(exe)
	fetcher, ok := drv.(adapter.QuotaFetcher)
	if !ok {
		t.Fatal("codex Driver must implement adapter.QuotaFetcher")
	}
	if fetcher.QuotaFreshTTL() != 2*time.Minute {
		t.Fatalf("QuotaFreshTTL() = %v, want 2m", fetcher.QuotaFreshTTL())
	}
	if fetcher.QuotaManualFloor() != 15*time.Second {
		t.Fatalf("QuotaManualFloor() = %v, want 15s", fetcher.QuotaManualFloor())
	}
	if fetcher.QuotaTimeout() != 15*time.Second {
		t.Fatalf("QuotaTimeout() = %v, want 15s", fetcher.QuotaTimeout())
	}

	disc := drv.(adapter.ModelDiscoverer)
	wantFP, err := disc.ContextFingerprint(ctx)
	if err != nil {
		t.Fatalf("ContextFingerprint: %v", err)
	}
	gotFP, err := fetcher.QuotaContextFingerprint(ctx)
	if err != nil || gotFP != wantFP {
		t.Fatalf("QuotaContextFingerprint = (%q, %v), want (%q, nil)", gotFP, err, wantFP)
	}

	t.Run("success_plus_with_extra_bucket_dedup", func(t *testing.T) {
		t.Setenv("MOCK_CODEX_QUOTA_MODE", "plus_success")
		res, err := fetcher.FetchQuotas(ctx)
		if err != nil {
			t.Fatalf("FetchQuotas failed: %v", err)
		}
		if res.ContextHash != wantFP {
			t.Fatalf("ContextHash = %q, want %q", res.ContextHash, wantFP)
		}
		if res.FetchedAt.IsZero() {
			t.Fatal("expected non-zero FetchedAt")
		}
		if len(res.Entries) != 1 {
			t.Fatalf("expected 1 entry, got %d", len(res.Entries))
		}
		e := res.Entries[0]
		if e.ID != "codex" || e.Harness != protocol.HarnessCodex || e.Source != protocol.QuotaSourceCodexRPC {
			t.Fatalf("unexpected entry header: %+v", e)
		}
		if e.AccountLabel != "a***@example.com" || e.Plan != "Plus" {
			t.Fatalf("unexpected account/plan: %q / %q", e.AccountLabel, e.Plan)
		}
		if e.CreditsBalance != "125 credits" || e.ResetCreditsAvail != 2 {
			t.Fatalf("unexpected credits: %q / reset=%d", e.CreditsBalance, e.ResetCreditsAvail)
		}
		// 2 primary/secondary from "codex" (deduped) + 1 from "codex_spark" = 3 windows.
		if len(e.Windows) != 3 {
			t.Fatalf("expected 3 deduplicated windows, got %d: %+v", len(e.Windows), e.Windows)
		}
		if e.Windows[0].Label != "5h" || e.Windows[0].UsedPercent != 25 || e.Windows[0].RemainingPercent != 75 || e.Windows[0].Status != protocol.QuotaWindowOK {
			t.Fatalf("unexpected window[0]: %+v", e.Windows[0])
		}
		if e.Windows[1].Label != "7d" || e.Windows[1].UsedPercent != 82 || e.Windows[1].RemainingPercent != 18 || e.Windows[1].Status != protocol.QuotaWindowWarning {
			t.Fatalf("unexpected window[1]: %+v", e.Windows[1])
		}
		if e.Windows[2].ID != "codex_spark:primary" || e.Windows[2].Group != "GPT-5.3-Codex-Spark" {
			t.Fatalf("unexpected window[2]: %+v", e.Windows[2])
		}
	})

	t.Run("account_read_best_effort_fallback", func(t *testing.T) {
		t.Setenv("MOCK_CODEX_QUOTA_MODE", "account_read_unsupported_but_limits_ok")
		res, err := fetcher.FetchQuotas(ctx)
		if err != nil {
			t.Fatalf("FetchQuotas should succeed when account/read is unsupported: %v", err)
		}
		if len(res.Entries) != 1 || res.Entries[0].Plan != "Plus" || len(res.Entries[0].Windows) != 3 {
			t.Fatalf("unexpected fallback quota result: %+v", res.Entries)
		}
	})

	t.Run("auth_required_account_nil", func(t *testing.T) {
		t.Setenv("MOCK_CODEX_QUOTA_MODE", "account_nil_auth_required")
		_, err := fetcher.FetchQuotas(ctx)
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailAuthRequired {
			t.Fatalf("expected QuotaFailAuthRequired, got %v", err)
		}
		if qErr.AllowsStale() {
			t.Fatal("auth_required must not allow stale cache")
		}
	})

	t.Run("auth_required_from_rate_limits_error", func(t *testing.T) {
		t.Setenv("MOCK_CODEX_QUOTA_MODE", "rate_limits_auth_required")
		_, err := fetcher.FetchQuotas(ctx)
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailAuthRequired {
			t.Fatalf("expected QuotaFailAuthRequired, got %v", err)
		}
	})

	for _, mode := range []string{"apikey_unsupported", "bedrock_unsupported", "gcp_unsupported"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("MOCK_CODEX_QUOTA_MODE", mode)
			_, err := fetcher.FetchQuotas(ctx)
			var qErr *adapter.QuotaError
			if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailUnsupported {
				t.Fatalf("mode %s: expected QuotaFailUnsupported, got %v", mode, err)
			}
			if qErr.AllowsStale() {
				t.Fatalf("mode %s: unsupported must not allow stale cache", mode)
			}
			if !strings.Contains(qErr.Error(), "codex login") || !strings.Contains(qErr.Error(), "ChatGPT subscription") {
				t.Fatalf("mode %s: expected actionable login explanation, got %q", mode, qErr.Error())
			}
		})
	}

	for _, mode := range []string{"transient_429", "transient_network"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("MOCK_CODEX_QUOTA_MODE", mode)
			_, err := fetcher.FetchQuotas(ctx)
			var qErr *adapter.QuotaError
			if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailTransient {
				t.Fatalf("mode %s: expected QuotaFailTransient, got %v", mode, err)
			}
			if !qErr.AllowsStale() {
				t.Fatalf("mode %s: transient error must allow stale cache", mode)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		t.Setenv("MOCK_CODEX_QUOTA_MODE", "hang")
		shortCtx, shortCancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer shortCancel()
		_, err := fetcher.FetchQuotas(shortCtx)
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailTimeout {
			t.Fatalf("expected QuotaFailTimeout, got %v", err)
		}
		if !qErr.AllowsStale() {
			t.Fatal("timeout must allow stale cache")
		}
	})

	t.Run("missing_executable", func(t *testing.T) {
		missingDrv := NewDriver(filepath.Join(t.TempDir(), "missing-codex.exe")).(adapter.QuotaFetcher)
		_, err := missingDrv.FetchQuotas(ctx)
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailMissingExecutable {
			t.Fatalf("expected QuotaFailMissingExecutable, got %v", err)
		}
		if qErr.AllowsStale() {
			t.Fatal("missing_executable must not allow stale cache")
		}
	})
}

func TestSessionLiveRateLimitsObserverEndToEndSparseMerge(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	sink := newQuotaTestSink()
	drv := NewDriver(quotaTestExecutable(t))
	handle, err := drv.StartSession(ctx, adapter.SessionConfig{
		SessionID:    "sess-codex-live-quota",
		WorktreePath: t.TempDir(),
		AccessMode:   protocol.AccessAsk,
		ExtraEnv: map[string]string{
			"MOCK_CODEX_SCENARIO": "live_rate_limits",
		},
		Sink: sink,
	})
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	defer func() { _ = handle.Close() }()

	obs, ok := handle.(adapter.QuotaLiveObserver)
	if !ok {
		t.Fatal("codex Session must implement adapter.QuotaLiveObserver")
	}

	var mu sync.Mutex
	var snapshots [][]protocol.UsageQuotaEntry
	obs.SetOnQuotasChanged(func(entries []protocol.UsageQuotaEntry) {
		// Call back into session methods that acquire s.mu to verify callback runs outside s.mu!
		_ = handle.Capabilities()
		mu.Lock()
		snapshots = append(snapshots, protocol.CloneUsageQuotaEntries(entries))
		mu.Unlock()
	})

	if err := handle.StartTurn(ctx, adapter.TurnRequest{
		TurnID: "turn-live-rl-1",
		Prompt: "Trigger live rate-limit notifications",
	}); err != nil {
		t.Fatalf("StartTurn failed: %v", err)
	}

	select {
	case <-sink.doneCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for turn completion")
	}

	mu.Lock()
	got := append([][]protocol.UsageQuotaEntry(nil), snapshots...)
	mu.Unlock()

	if len(got) != 3 {
		t.Fatalf("expected 3 live quota updates, got %d: %+v", len(got), got)
	}

	// Update #1: full Pro snapshot.
	u1 := got[0][0]
	if u1.Source != protocol.QuotaSourceCodexLive || u1.Plan != "Pro" || u1.CreditsBalance != "250 credits" {
		t.Fatalf("unexpected update #1 metadata: %+v", u1)
	}
	if len(u1.Windows) != 2 || u1.Windows[0].UsedPercent != 20 || u1.Windows[1].UsedPercent != 45 {
		t.Fatalf("unexpected update #1 windows: %+v", u1.Windows)
	}

	// Update #2: sparse update (only primary.usedPercent=85) MUST preserve planType, credits, 5h duration/resetsAt, and 7d window!
	u2 := got[1][0]
	if u2.Source != protocol.QuotaSourceCodexLive || u2.Plan != "Pro" || u2.CreditsBalance != "250 credits" {
		t.Fatalf("sparse update #2 cleared prior metadata: %+v", u2)
	}
	if len(u2.Windows) != 2 {
		t.Fatalf("sparse update #2 dropped secondary window: %+v", u2.Windows)
	}
	if u2.Windows[0].Label != "5h" || u2.Windows[0].DurationMinutes != 300 || u2.Windows[0].UsedPercent != 85 ||
		u2.Windows[0].RemainingPercent != 15 || u2.Windows[0].Status != protocol.QuotaWindowWarning ||
		u2.Windows[0].ResetsAt == nil || u2.Windows[0].ResetsAt.Unix() != 1797400000 {
		t.Fatalf("sparse update #2 did not properly merge primary window: %+v", u2.Windows[0])
	}
	if u2.Windows[1].Label != "7d" || u2.Windows[1].UsedPercent != 45 || u2.Windows[1].ResetsAt == nil || u2.Windows[1].ResetsAt.Unix() != 1797900000 {
		t.Fatalf("sparse update #2 altered preserved secondary window: %+v", u2.Windows[1])
	}

	// Update #3: separate bucket `codex_spark` MUST preserve primary `codex` windows and append extra bucket.
	u3 := got[2][0]
	if u3.Plan != "Pro" || u3.CreditsBalance != "250 credits" {
		t.Fatalf("update #3 cleared plan/credits: %+v", u3)
	}
	if len(u3.Windows) != 3 {
		t.Fatalf("update #3 expected 3 windows (primary 5h/7d + codex_spark 5h), got %d: %+v", len(u3.Windows), u3.Windows)
	}
	if u3.Windows[0].UsedPercent != 85 || u3.Windows[1].UsedPercent != 45 {
		t.Fatalf("update #3 clobbered primary bucket windows: %+v", u3.Windows[:2])
	}
	if u3.Windows[2].ID != "codex_spark:primary" || u3.Windows[2].Group != "GPT-5.3-Codex-Spark" || u3.Windows[2].UsedPercent != 12 {
		t.Fatalf("update #3 unexpected extra bucket window: %+v", u3.Windows[2])
	}
}

func TestSessionLiveRateLimitsPreservesAccountInfoAndInvokesOutsideLock(t *testing.T) {
	email := "carol.dev@example.org"
	ws := "Core Team"
	s := &Session{
		sessionID: "sess-unit-rl",
		lastAccountInfo: &codexAccount{
			Type:          "chatgpt",
			Email:         &email,
			PlanType:      "team",
			WorkspaceName: &ws,
		},
	}

	var calls [][]protocol.UsageQuotaEntry
	s.SetOnQuotasChanged(func(entries []protocol.UsageQuotaEntry) {
		// Acquiring s.mu via Capabilities() verifies lock is NOT held during callback.
		_ = s.Capabilities()
		calls = append(calls, protocol.CloneUsageQuotaEntries(entries))
	})

	s.handleNotification(codexEnvelope{
		Method: "account/rateLimits/updated",
		Params: json.RawMessage(`{
			"rateLimits": {
				"primary": {"usedPercent": 40, "windowDurationMins": 300, "resetsAt": 1797400000}
			}
		}`),
	})
	// Second sparse update omits planType and sends "unknown" — must NOT clear "Team".
	s.handleNotification(codexEnvelope{
		Method: "account/rateLimits/updated",
		Params: json.RawMessage(`{
			"rateLimits": {
				"planType": "unknown",
				"primary": {"usedPercent": 65}
			}
		}`),
	})

	if len(calls) != 2 {
		t.Fatalf("expected 2 callbacks, got %d", len(calls))
	}
	if calls[0][0].AccountLabel != "c***@example.org · Core Team" || calls[0][0].Plan != "Team" {
		t.Fatalf("unexpected first callback account/plan: %+v", calls[0][0])
	}
	if calls[1][0].AccountLabel != "c***@example.org · Core Team" || calls[1][0].Plan != "Team" {
		t.Fatalf("sparse update cleared account/plan: %+v", calls[1][0])
	}
	if len(calls[1][0].Windows) != 1 || calls[1][0].Windows[0].UsedPercent != 65 || calls[1][0].Windows[0].DurationMinutes != 300 {
		t.Fatalf("unexpected merged window on second callback: %+v", calls[1][0].Windows)
	}
}
