package omp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestOMPQuotaThrottleConstantsAndFingerprint(t *testing.T) {
	d := NewDriver("").(*Driver)
	if got := d.QuotaFreshTTL(); got != 3*time.Minute {
		t.Fatalf("QuotaFreshTTL() = %v, want 3m", got)
	}
	if got := d.QuotaManualFloor(); got != 30*time.Second {
		t.Fatalf("QuotaManualFloor() = %v, want 30s", got)
	}
	if got := d.QuotaTimeout(); got != 20*time.Second {
		t.Fatalf("QuotaTimeout() = %v, want 20s", got)
	}

	fp1, err := d.QuotaContextFingerprint(context.Background())
	if err != nil {
		t.Fatalf("QuotaContextFingerprint failed: %v", err)
	}
	if len(fp1) != 64 {
		t.Fatalf("expected 64-char SHA-256 hex fingerprint, got len=%d (%q)", len(fp1), fp1)
	}
	fp2, err := d.QuotaContextFingerprint(context.Background())
	if err != nil || fp1 != fp2 {
		t.Fatalf("QuotaContextFingerprint not deterministic: %q vs %q (err=%v)", fp1, fp2, err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.QuotaContextFingerprint(canceledCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from QuotaContextFingerprint, got %v", err)
	}
}

func TestOMPQuotaParsingMultipleReportsAndSchemaDetails(t *testing.T) {
	sampleJSON := `{
		"generatedAt": 1797399710892,
		"reports": [
			{
				"provider": "openai-codex",
				"fetchedAt": 1788750000000,
				"limits": [
					{
						"id": "openai-codex:primary",
						"label": "5 hour",
						"scope": {
							"provider": "openai-codex",
							"accountId": "acct_12345678",
							"orgId": "org_abc",
							"modelId": "gpt-5.3-codex",
							"tier": "plus",
							"windowId": "5h"
						},
						"window": {
							"id": "5h",
							"label": "5 hour",
							"durationMs": 18000000,
							"resetsAt": 1788758180000
						},
						"amount": {
							"used": 15.4,
							"limit": 100,
							"remaining": 84.6,
							"usedFraction": 0.154,
							"remainingFraction": 0.846,
							"unit": "percent"
						},
						"status": "ok",
						"notes": ["Primary rolling window"]
					},
					{
						"id": "openai-codex:weekly",
						"label": "Weekly",
						"window": {
							"id": "7d",
							"durationMs": 604800000,
							"resetsAt": "2026-12-23T00:00:00Z"
						},
						"amount": {
							"used": 85,
							"limit": 100,
							"remaining": 15,
							"unit": "percent"
						},
						"status": "ok"
					}
				],
				"resetCredits": { "availableCount": 2 },
				"notes": ["ChatGPT OAuth quota", "Refreshes automatically"],
				"metadata": {
					"email": "alice@example.com",
					"plan": "pro",
					"tier": "plus",
					"orgName": "Acme",
					"accountId": "acct_12345678"
				}
			},
			{
				"provider": "anthropic",
				"limits": [
					{
						"id": "anthropic:extra",
						"label": "Extra usage",
						"scope": {
							"provider": "anthropic",
							"accountId": "acct_anthropic_99",
							"tier": "max"
						},
						"window": {
							"id": "30d",
							"durationMs": 2592000000,
							"resetsAt": 1788758180
						},
						"amount": {
							"used": 12.5,
							"limit": 50,
							"remaining": 37.5,
							"unit": "usd"
						},
						"status": "ok"
					}
				],
				"metadata": {
					"orgName": "StudioLabs"
				}
			},
			{
				"provider": "custom-private-gw",
				"limits": [
					{
						"id": "gw:scope-fallback",
						"scope": {
							"accountId": "usr_987654321",
							"tier": "promax"
						},
						"amount": {
							"remainingFraction": 0.0
						}
					}
				],
				"metadata": {}
			}
		],
		"accountsWithoutUsage": [
			{ "provider": "deepseek", "type": "api_key", "email": "dev@example.com", "accountId": "ds-1" }
		],
		"disabledCredentials": [],
		"capacity": {}
	}`

	d := NewDriver("").(*Driver)
	var gotArgs []string
	d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
		gotArgs = slices.Clone(args)
		return []byte(sampleJSON), "", nil
	}

	expectedHash, err := d.QuotaContextFingerprint(context.Background())
	if err != nil {
		t.Fatalf("QuotaContextFingerprint: %v", err)
	}

	before := time.Now().UTC().Add(-time.Second)
	res, err := d.FetchQuotas(context.Background())
	if err != nil {
		t.Fatalf("FetchQuotas failed: %v", err)
	}

	if !slices.Equal(gotArgs, []string{"usage", "--json"}) {
		t.Fatalf("args = %v, want [usage --json]", gotArgs)
	}
	if res.ContextHash != expectedHash {
		t.Fatalf("ContextHash = %q, want %q", res.ContextHash, expectedHash)
	}
	if res.FetchedAt.Before(before) {
		t.Fatalf("QuotaFetchResult.FetchedAt = %v, want recent wall-clock time >= %v", res.FetchedAt, before)
	}
	if len(res.Entries) != 3 {
		t.Fatalf("len(Entries) = %d, want 3", len(res.Entries))
	}

	// Entry 0: openai-codex
	e0 := res.Entries[0]
	if e0.ID != "omp:openai-codex:0" ||
		e0.Harness != protocol.HarnessOMP ||
		e0.Provider != "openai-codex" ||
		e0.DisplayName != "OMP · OpenAI Codex" ||
		e0.Brand != protocol.BrandOpenAI ||
		e0.AccountLabel != "a***@example.com" ||
		e0.Plan != "Pro" ||
		e0.Status != protocol.QuotaStatusReady ||
		e0.Source != protocol.QuotaSourceOMPCLI ||
		e0.ResetCreditsAvail != 2 ||
		e0.Note != "ChatGPT OAuth quota · Refreshes automatically" {
		t.Fatalf("entry[0] mismatch: %+v", e0)
	}
	if strings.Contains(e0.AccountLabel, "alice") {
		t.Fatalf("raw email leaked into AccountLabel: %q", e0.AccountLabel)
	}
	wantFetched0 := time.UnixMilli(1788750000000).UTC()
	if e0.FetchedAt == nil || !e0.FetchedAt.Equal(wantFetched0) {
		t.Fatalf("entry[0].FetchedAt = %v, want %v", e0.FetchedAt, wantFetched0)
	}
	if len(e0.Windows) != 2 {
		t.Fatalf("len(entry[0].Windows) = %d, want 2", len(e0.Windows))
	}

	w0 := e0.Windows[0]
	if w0.ID != "openai-codex:primary" ||
		w0.Group != "gpt-5.3-codex" ||
		w0.Label != "5 hour" ||
		w0.WindowKind != protocol.QuotaWindowKind5H ||
		w0.DurationMinutes != 300 ||
		!w0.HasPercent ||
		w0.UsedPercent != 15.4 ||
		w0.RemainingPercent != 84.6 ||
		w0.Unit != "percent" ||
		w0.Status != protocol.QuotaWindowOK ||
		w0.Note != "Primary rolling window" {
		t.Fatalf("entry[0].Windows[0] mismatch: %+v", w0)
	}
	if w0.AmountUsed == nil || *w0.AmountUsed != 15.4 ||
		w0.AmountLimit == nil || *w0.AmountLimit != 100 ||
		w0.AmountRemaining == nil || *w0.AmountRemaining != 84.6 {
		t.Fatalf("entry[0].Windows[0] amounts mismatch: used=%v limit=%v rem=%v", w0.AmountUsed, w0.AmountLimit, w0.AmountRemaining)
	}
	wantReset0 := time.UnixMilli(1788758180000).UTC()
	if w0.ResetsAt == nil || !w0.ResetsAt.Equal(wantReset0) {
		t.Fatalf("entry[0].Windows[0].ResetsAt = %v, want %v", w0.ResetsAt, wantReset0)
	}

	w1 := e0.Windows[1]
	if w1.WindowKind != protocol.QuotaWindowKindWeekly ||
		w1.DurationMinutes != 10080 ||
		w1.UsedPercent != 85 ||
		w1.RemainingPercent != 15 ||
		w1.Status != protocol.QuotaWindowWarning {
		t.Fatalf("entry[0].Windows[1] mismatch: %+v", w1)
	}
	wantReset1 := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	if w1.ResetsAt == nil || !w1.ResetsAt.Equal(wantReset1) {
		t.Fatalf("entry[0].Windows[1].ResetsAt = %v, want %v", w1.ResetsAt, wantReset1)
	}

	// Entry 1: anthropic (falls back to generatedAt, orgName masked, limit.scope.tier -> Max, epoch seconds resetsAt)
	e1 := res.Entries[1]
	if e1.ID != "omp:anthropic:1" ||
		e1.DisplayName != "OMP · Anthropic" ||
		e1.Brand != protocol.BrandAnthropic ||
		e1.AccountLabel != protocol.MaskAccountLabel("StudioLabs") ||
		e1.Plan != "Max" {
		t.Fatalf("entry[1] mismatch: %+v", e1)
	}
	wantGen := time.UnixMilli(1797399710892).UTC()
	if e1.FetchedAt == nil || !e1.FetchedAt.Equal(wantGen) {
		t.Fatalf("entry[1].FetchedAt = %v, want generatedAt %v", e1.FetchedAt, wantGen)
	}
	w10 := e1.Windows[0]
	if w10.WindowKind != protocol.QuotaWindowKindMonthly ||
		w10.DurationMinutes != 43200 ||
		w10.UsedPercent != 25 ||
		w10.RemainingPercent != 75 ||
		w10.Unit != "usd" {
		t.Fatalf("entry[1].Windows[0] mismatch: %+v", w10)
	}
	wantSecReset := time.Unix(1788758180, 0).UTC()
	if w10.ResetsAt == nil || !w10.ResetsAt.Equal(wantSecReset) {
		t.Fatalf("entry[1].Windows[0].ResetsAt = %v, want %v", w10.ResetsAt, wantSecReset)
	}

	// Entry 2: unknown provider falls back to BrandOMP, scope accountId & tier, remainingFraction=0 -> exhausted.
	e2 := res.Entries[2]
	if e2.ID != "omp:custom-private-gw:2" ||
		e2.Brand != protocol.BrandOMP ||
		e2.AccountLabel != protocol.MaskAccountLabel("usr_987654321") ||
		e2.Plan != "Pro Max" {
		t.Fatalf("entry[2] mismatch: %+v", e2)
	}
	if len(e2.Windows) != 1 || e2.Windows[0].UsedPercent != 100 || e2.Windows[0].RemainingPercent != 0 || e2.Windows[0].Status != protocol.QuotaWindowExhausted {
		t.Fatalf("entry[2].Windows[0] mismatch: %+v", e2.Windows)
	}
}

func TestOMPQuotaResolveUsedFractionPrecedence(t *testing.T) {
	f := func(v float64) *float64 { return &v }

	cases := []struct {
		name     string
		amt      *ompUsageAmount
		wantUsed float64
		wantRem  float64
		wantHas  bool
	}{
		{
			name: "1. usedFraction wins over used/limit and remainingFraction",
			amt: &ompUsageAmount{
				UsedFraction:      f(0.321),
				Used:              f(90),
				Limit:             f(100),
				RemainingFraction: f(0.1),
				Unit:              "percent",
			},
			wantUsed: 32.1,
			wantRem:  67.9,
			wantHas:  true,
		},
		{
			name: "2. used/limit wins over unit=percent and remainingFraction",
			amt: &ompUsageAmount{
				Used:              f(25),
				Limit:             f(200),
				RemainingFraction: f(0.1),
				Unit:              "percent",
			},
			wantUsed: 12.5,
			wantRem:  87.5,
			wantHas:  true,
		},
		{
			name: "3. unit=percent with used wins over remainingFraction when limit missing",
			amt: &ompUsageAmount{
				Used:              f(63.4),
				RemainingFraction: f(0.9),
				Unit:              "percent",
			},
			wantUsed: 63.4,
			wantRem:  36.6,
			wantHas:  true,
		},
		{
			name: "4. remainingFraction fallback",
			amt: &ompUsageAmount{
				RemainingFraction: f(0.25),
			},
			wantUsed: 75.0,
			wantRem:  25.0,
			wantHas:  true,
		},
		{
			name:     "5. nil amount returns hasPct=false",
			amt:      nil,
			wantUsed: 0,
			wantRem:  0,
			wantHas:  false,
		},
		{
			name: "6. out-of-range fraction clamped to [0, 100]",
			amt: &ompUsageAmount{
				UsedFraction: f(1.45),
			},
			wantUsed: 100,
			wantRem:  0,
			wantHas:  true,
		},
		{
			name: "7. negative fraction clamped to 0",
			amt: &ompUsageAmount{
				UsedFraction: f(-0.2),
			},
			wantUsed: 0,
			wantRem:  100,
			wantHas:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			used, rem, has := resolveOMPUsedPercent(tc.amt)
			if has != tc.wantHas || used != tc.wantUsed || rem != tc.wantRem {
				t.Fatalf("resolveOMPUsedPercent() = (used=%v, rem=%v, has=%v), want (%v, %v, %v)",
					used, rem, has, tc.wantUsed, tc.wantRem, tc.wantHas)
			}
		})
	}
}

func TestOMPQuotaFlexibleTimestampParsing(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want *time.Time
	}{
		{
			name: "epoch millis",
			raw:  `1788758180000`,
			want: ptrTime(time.UnixMilli(1788758180000).UTC()),
		},
		{
			name: "epoch seconds",
			raw:  `1788758180`,
			want: ptrTime(time.Unix(1788758180, 0).UTC()),
		},
		{
			name: "RFC3339",
			raw:  `"2026-12-16T09:33:17Z"`,
			want: ptrTime(time.Date(2026, 12, 16, 9, 33, 17, 0, time.UTC)),
		},
		{
			name: "RFC3339Nano",
			raw:  `"2026-12-16T09:33:17.500Z"`,
			want: ptrTime(time.Date(2026, 12, 16, 9, 33, 17, 500000000, time.UTC)),
		},
		{
			name: "null",
			raw:  `null`,
			want: nil,
		},
		{
			name: "zero",
			raw:  `0`,
			want: nil,
		},
		{
			name: "empty string",
			raw:  `""`,
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseFlexibleTimestamp(json.RawMessage(tc.raw))
			if tc.want == nil {
				if got != nil {
					t.Fatalf("parseFlexibleTimestamp(%s) = %v, want nil", tc.raw, got)
				}
				return
			}
			if got == nil || !got.Equal(*tc.want) {
				t.Fatalf("parseFlexibleTimestamp(%s) = %v, want %v", tc.raw, got, *tc.want)
			}
		})
	}
}

func TestOMPQuotaEmptyReportsHandling(t *testing.T) {
	t.Run("no reports and no accounts returns QuotaFailAuthRequired", func(t *testing.T) {
		d := NewDriver("").(*Driver)
		d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
			return []byte(`{"generatedAt":1797399710892,"reports":[],"accountsWithoutUsage":[],"disabledCredentials":[]}`), "", nil
		}
		_, err := d.FetchQuotas(context.Background())
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailAuthRequired {
			t.Fatalf("expected QuotaFailAuthRequired, got %v", err)
		}
		if qErr.AllowsStale() {
			t.Fatal("QuotaFailAuthRequired must not allow stale retention")
		}
		if !strings.Contains(err.Error(), "omp login") {
			t.Fatalf("expected error to mention `omp login`, got %q", err.Error())
		}
	})

	t.Run("no reports but accountsWithoutUsage and disabledCredentials returns summary unsupported entry", func(t *testing.T) {
		d := NewDriver("").(*Driver)
		d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
			return []byte(`{
				"generatedAt": 1797399710892,
				"reports": [],
				"accountsWithoutUsage": [
					{"provider":"deepseek","type":"api_key","email":"secret@example.com","accountId":"ds-1"},
					{"provider":"openrouter","type":"api_key","email":"secret2@example.com","accountId":"or-2"}
				],
				"disabledCredentials": [
					{"provider":"anthropic","type":"oauth","email":"disabled@example.com","reason":"invalid_grant"}
				]
			}`), "", nil
		}

		res, err := d.FetchQuotas(context.Background())
		if err != nil {
			t.Fatalf("expected unsupported summary entry without error, got %v", err)
		}
		if len(res.Entries) != 1 {
			t.Fatalf("len(Entries) = %d, want 1", len(res.Entries))
		}
		e := res.Entries[0]
		if e.ID != "omp" ||
			e.Harness != protocol.HarnessOMP ||
			e.DisplayName != "OMP" ||
			e.Brand != protocol.BrandOMP ||
			e.Status != protocol.QuotaStatusUnsupported ||
			e.Source != protocol.QuotaSourceOMPCLI {
			t.Fatalf("unexpected summary entry: %+v", e)
		}
		if e.Windows == nil || len(e.Windows) != 0 {
			t.Fatalf("expected non-nil empty Windows slice, got %#v", e.Windows)
		}
		if !strings.Contains(e.Note, "2") || !strings.Contains(e.Note, "1") {
			t.Fatalf("expected Note to summarize counts (2 without usage, 1 disabled), got %q", e.Note)
		}
		if strings.Contains(e.Note, "secret@example.com") || strings.Contains(e.Note, "disabled@example.com") {
			t.Fatalf("summary Note must never leak raw emails: %q", e.Note)
		}
	})
}

func TestOMPQuotaErrorClassification(t *testing.T) {
	cases := []struct {
		name      string
		stdout    string
		stderr    string
		runErr    error
		wantCode  adapter.QuotaFetchCode
		wantStale bool
	}{
		{
			name:      "timeout",
			runErr:    context.DeadlineExceeded,
			wantCode:  adapter.QuotaFailTimeout,
			wantStale: true,
		},
		{
			name:      "auth required",
			stderr:    "Authentication required: please run omp login",
			runErr:    errors.New("exit status 1"),
			wantCode:  adapter.QuotaFailAuthRequired,
			wantStale: false,
		},
		{
			name:      "unknown subcommand",
			stderr:    "error: unknown command 'usage'",
			runErr:    errors.New("exit status 2"),
			wantCode:  adapter.QuotaFailUnsupported,
			wantStale: false,
		},
		{
			name:      "rate limit transient",
			stderr:    "HTTP 429 Too Many Requests",
			runErr:    errors.New("exit status 1"),
			wantCode:  adapter.QuotaFailTransient,
			wantStale: true,
		},
		{
			name:      "malformed json",
			stdout:    "{invalid",
			wantCode:  adapter.QuotaFailFailed,
			wantStale: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := NewDriver("").(*Driver)
			d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
				return []byte(tc.stdout), tc.stderr, tc.runErr
			}
			_, err := d.FetchQuotas(context.Background())
			var qErr *adapter.QuotaError
			if !errors.As(err, &qErr) {
				t.Fatalf("expected *adapter.QuotaError, got %T: %v", err, err)
			}
			if qErr.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q (err=%v)", qErr.Code, tc.wantCode, err)
			}
			if qErr.AllowsStale() != tc.wantStale {
				t.Fatalf("AllowsStale() = %v, want %v", qErr.AllowsStale(), tc.wantStale)
			}
		})
	}

	t.Run("missing binary returns QuotaFailMissingExecutable", func(t *testing.T) {
		missingBin := filepath.Join(t.TempDir(), "nonexistent-omp.exe")
		d := NewDriver(missingBin).(*Driver)
		_, err := d.FetchQuotas(context.Background())
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailMissingExecutable {
			t.Fatalf("expected QuotaFailMissingExecutable, got %v", err)
		}
		if qErr.AllowsStale() {
			t.Fatal("QuotaFailMissingExecutable must invalidate stale cache")
		}
	})
}

func ptrTime(t time.Time) *time.Time {
	return &t
}
