package acp

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestAntigravityQuotaComplianceBlocksPrintFlagsBeforeRunner(t *testing.T) {
	forbiddenCases := []struct {
		name      string
		args      []string
		wantPrint bool
	}{
		{name: "short -p", args: []string{"-p", "/usage", "--output-format", "json"}, wantPrint: true},
		{name: "long --print", args: []string{"--print", "/usage"}, wantPrint: true},
		{name: "long --prompt", args: []string{"--prompt", "/usage"}, wantPrint: true},
		{name: "short -p=", args: []string{"-p=/usage"}, wantPrint: true},
		{name: "long --print=", args: []string{"--print=json"}, wantPrint: true},
		{name: "long --prompt=", args: []string{"--prompt=usage"}, wantPrint: true},
		{name: "mixed usage and -p", args: []string{"usage", "--json", "-p"}, wantPrint: true},
		{name: "missing --json", args: []string{"usage"}, wantPrint: false},
		{name: "extra flag", args: []string{"usage", "--json", "--verbose"}, wantPrint: false},
		{name: "acp args instead of usage", args: []string{"acp", "--stdio", "--disable-telemetry"}, wantPrint: false},
		{name: "empty args", args: []string{}, wantPrint: false},
	}

	for _, tc := range forbiddenCases {
		t.Run(tc.name, func(t *testing.T) {
			d := NewAntigravityDriver("").(*Driver)
			d.testUsageArgsOverride = tc.args

			runnerCalled := false
			spawnCalled := false
			d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
				runnerCalled = true
				return nil, "", nil
			}
			d.testSpawnAttempted = func(binary string, args []string) {
				spawnCalled = true
			}

			_, err := d.FetchQuotas(context.Background())
			if err == nil {
				t.Fatalf("expected compliance error for args %v, got nil", tc.args)
			}
			if runnerCalled {
				t.Fatalf("testQuotaRunner MUST NOT be invoked when compliance gate rejects %v", tc.args)
			}
			if spawnCalled {
				t.Fatalf("subprocess spawn MUST NOT be attempted when compliance gate rejects %v", tc.args)
			}

			var qErr *adapter.QuotaError
			if !errors.As(err, &qErr) {
				t.Fatalf("expected *adapter.QuotaError, got %T: %v", err, err)
			}
			var rpcErr *protocol.RPCError
			if !errors.As(err, &rpcErr) {
				t.Fatalf("expected wrapped *protocol.RPCError, got %v", err)
			}
			if tc.wantPrint && rpcErr.ErrorCode != protocol.ErrAntigravityPrintBlocked {
				t.Fatalf("expected ErrorCode %q for %v, got %q", protocol.ErrAntigravityPrintBlocked, tc.args, rpcErr.ErrorCode)
			}
		})
	}
}

func TestAntigravityQuotaThrottleConstantsAndFingerprint(t *testing.T) {
	d := NewAntigravityDriver("").(*Driver)
	if got := d.QuotaFreshTTL(); got != 10*time.Minute {
		t.Fatalf("QuotaFreshTTL() = %v, want 10m", got)
	}
	if got := d.QuotaManualFloor(); got != 30*time.Second {
		t.Fatalf("QuotaManualFloor() = %v, want 30s", got)
	}
	if got := d.QuotaTimeout(); got != 15*time.Second {
		t.Fatalf("QuotaTimeout() = %v, want 15s", got)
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

func TestAntigravityQuotaParsingAndBucketSorting(t *testing.T) {
	sampleJSON := `{
		"conversation_id": "",
		"status": "SUCCESS",
		"response": "Usage summary",
		"command": {
			"name": "usage",
			"data": {
				"description": "Within each group, models share a weekly limit and a 5-hour limit.",
				"groups": [
					{
						"name": "Gemini Models",
						"description": "Models within this group: Gemini 4 Neon, Gemini Flash",
						"buckets": [
							{
								"id": "gemini-weekly",
								"name": "Weekly Limit Remaining",
								"description": "  You have used some of your weekly limit.  ",
								"window": "weekly",
								"remaining_fraction": 0.6399603486061096,
								"reset_time": "2026-12-19T23:19:12Z"
							},
							{
								"id": "gemini-custom-first",
								"name": "Burst Pool",
								"window": "burst",
								"remaining_fraction": 0.5
							},
							{
								"id": "gemini-5h",
								"name": "Five Hour Limit Remaining",
								"window": "5h",
								"remaining_fraction": 0.9776697754859924,
								"reset_time": "2026-12-16T09:33:17.250Z"
							},
							{
								"id": "gemini-monthly",
								"name": "Monthly Pool",
								"window": "monthly",
								"remaining_fraction": 0.15
							}
						]
					},
					{
						"name": "Partner Models",
						"description": "Partner frontier models",
						"buckets": [
							{
								"id": "",
								"name": "Weekly Limit Remaining",
								"window": "weekly",
								"remaining_fraction": 0.0,
								"reset_time": "2026-12-20T00:00:00Z"
							},
							{
								"id": "partner-5h",
								"name": "Five Hour Limit Remaining",
								"window": "5h"
							}
						]
					}
				]
			}
		}
	}`

	d := NewAntigravityDriver("").(*Driver)
	var gotArgs []string
	d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
		gotArgs = slices.Clone(args)
		return []byte(sampleJSON), "", nil
	}

	expectedHash, err := d.QuotaContextFingerprint(context.Background())
	if err != nil {
		t.Fatalf("QuotaContextFingerprint: %v", err)
	}

	res, err := d.FetchQuotas(context.Background())
	if err != nil {
		t.Fatalf("FetchQuotas failed: %v", err)
	}

	if !slices.Equal(gotArgs, []string{"usage", "--json"}) {
		t.Fatalf("runner args = %v, want [usage --json]", gotArgs)
	}
	if res.ContextHash != expectedHash {
		t.Fatalf("ContextHash = %q, want %q", res.ContextHash, expectedHash)
	}
	if res.FetchedAt.IsZero() {
		t.Fatal("expected non-zero FetchedAt")
	}
	if len(res.Entries) != 1 {
		t.Fatalf("len(Entries) = %d, want 1", len(res.Entries))
	}

	entry := res.Entries[0]
	if entry.ID != "agy" ||
		entry.Harness != protocol.HarnessAntigravity ||
		entry.Provider != "google-antigravity" ||
		entry.DisplayName != "Antigravity" ||
		entry.Brand != protocol.BrandAntigravity ||
		entry.Status != protocol.QuotaStatusReady ||
		entry.Source != protocol.QuotaSourceAgyCLI {
		t.Fatalf("unexpected entry header: %+v", entry)
	}
	if entry.Note != "Within each group, models share a weekly limit and a 5-hour limit." {
		t.Fatalf("unexpected entry note: %q", entry.Note)
	}
	if entry.FetchedAt == nil || entry.FetchedAt.IsZero() {
		t.Fatal("expected non-nil entry.FetchedAt")
	}
	if len(entry.Windows) != 6 {
		t.Fatalf("len(Windows) = %d, want 6: %+v", len(entry.Windows), entry.Windows)
	}

	// Group 1 order must be: 5h -> weekly -> custom-first -> monthly (preserving order of non-5h/weekly).
	w0 := entry.Windows[0]
	if w0.ID != "gemini-5h" ||
		w0.Group != "Gemini Models" ||
		w0.GroupDescription != "Models within this group: Gemini 4 Neon, Gemini Flash" ||
		w0.WindowKind != protocol.QuotaWindowKind5H ||
		w0.Label != "5h" ||
		w0.DurationMinutes != 300 ||
		!w0.HasPercent ||
		w0.RemainingPercent != 97.8 ||
		w0.UsedPercent != 2.2 ||
		w0.Status != protocol.QuotaWindowOK {
		t.Fatalf("window[0] (5h) mismatch: %+v", w0)
	}
	wantReset0 := time.Date(2026, 12, 16, 9, 33, 17, 250000000, time.UTC)
	if w0.ResetsAt == nil || !w0.ResetsAt.Equal(wantReset0) {
		t.Fatalf("window[0].ResetsAt = %v, want %v", w0.ResetsAt, wantReset0)
	}

	w1 := entry.Windows[1]
	if w1.ID != "gemini-weekly" ||
		w1.WindowKind != protocol.QuotaWindowKindWeekly ||
		w1.Label != "Weekly" ||
		w1.DurationMinutes != 10080 ||
		!w1.HasPercent ||
		w1.RemainingPercent != 64.0 ||
		w1.UsedPercent != 36.0 ||
		w1.Status != protocol.QuotaWindowOK ||
		w1.Note != "You have used some of your weekly limit." {
		t.Fatalf("window[1] (weekly) mismatch: %+v", w1)
	}
	wantReset1 := time.Date(2026, 12, 19, 23, 19, 12, 0, time.UTC)
	if w1.ResetsAt == nil || !w1.ResetsAt.Equal(wantReset1) {
		t.Fatalf("window[1].ResetsAt = %v, want %v", w1.ResetsAt, wantReset1)
	}

	w2 := entry.Windows[2]
	if w2.ID != "gemini-custom-first" || w2.WindowKind != protocol.QuotaWindowKindCustom || w2.Label != "Burst Pool" || w2.DurationMinutes != 0 {
		t.Fatalf("window[2] (custom) mismatch: %+v", w2)
	}

	w3 := entry.Windows[3]
	if w3.ID != "gemini-monthly" || w3.WindowKind != protocol.QuotaWindowKindMonthly || w3.UsedPercent != 85.0 || w3.Status != protocol.QuotaWindowWarning {
		t.Fatalf("window[3] (monthly warning) mismatch: %+v", w3)
	}

	// Group 2: 5h (missing remaining_fraction -> unknown) before weekly (0.0 remaining -> exhausted, fallback ID).
	w4 := entry.Windows[4]
	if w4.ID != "partner-5h" || w4.Group != "Partner Models" || w4.HasPercent || w4.Status != protocol.QuotaWindowUnknown {
		t.Fatalf("window[4] (missing fraction) mismatch: %+v", w4)
	}
	w5 := entry.Windows[5]
	if w5.ID != "Partner Models:weekly" || !w5.HasPercent || w5.RemainingPercent != 0 || w5.UsedPercent != 100 || w5.Status != protocol.QuotaWindowExhausted {
		t.Fatalf("window[5] (exhausted fallback ID) mismatch: %+v", w5)
	}
}

func TestAntigravityQuotaMinVersionGating(t *testing.T) {
	t.Run("older version rejected before runner", func(t *testing.T) {
		for _, ver := range []string{"1.5.21", "v1.4.99", "agy 1.5.0 (old)"} {
			d := NewAntigravityDriver("").(*Driver)
			d.testQuotaVersion = ver
			called := false
			d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
				called = true
				return nil, "", nil
			}
			_, err := d.FetchQuotas(context.Background())
			if called {
				t.Fatalf("version %q should be rejected before invoking testQuotaRunner", ver)
			}
			var qErr *adapter.QuotaError
			if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailUnsupported {
				t.Fatalf("version %q: got err=%v, want QuotaFailUnsupported", ver, err)
			}
			if qErr.AllowsStale() {
				t.Fatalf("QuotaFailUnsupported must not allow stale retention")
			}
		}
	})

	t.Run("minimum supported and newer versions allowed", func(t *testing.T) {
		okJSON := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[]}}}`
		for _, ver := range []string{"1.5.22", "agy 1.5.30", "v2.0.0-beta.1", "dev"} {
			d := NewAntigravityDriver("").(*Driver)
			d.testQuotaVersion = ver
			called := false
			d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
				called = true
				return []byte(okJSON), "", nil
			}
			res, err := d.FetchQuotas(context.Background())
			if err != nil {
				t.Fatalf("version %q unexpectedly failed: %v", ver, err)
			}
			if !called || len(res.Entries) != 1 || res.Entries[0].Status != protocol.QuotaStatusReady {
				t.Fatalf("version %q unexpected result: called=%v res=%+v", ver, called, res)
			}
		}
	})
}

func TestAntigravityQuotaErrorClassification(t *testing.T) {
	cases := []struct {
		name       string
		stdout     string
		stderr     string
		runErr     error
		wantCode   adapter.QuotaFetchCode
		wantStale  bool
	}{
		{
			name:      "non-success auth status",
			stdout:    `{"status":"ERROR","response":"Not signed in. Please sign in to Antigravity."}`,
			wantCode:  adapter.QuotaFailAuthRequired,
			wantStale: false,
		},
		{
			name:      "unknown usage subcommand",
			stderr:    `error: unknown command 'usage'`,
			runErr:    errors.New("exit status 2"),
			wantCode:  adapter.QuotaFailUnsupported,
			wantStale: false,
		},
		{
			name:      "timeout",
			runErr:    context.DeadlineExceeded,
			wantCode:  adapter.QuotaFailTimeout,
			wantStale: true,
		},
		{
			name:      "rate limit transient",
			stderr:    `HTTP 429 Too Many Requests: try again later`,
			runErr:    errors.New("exit status 1"),
			wantCode:  adapter.QuotaFailTransient,
			wantStale: true,
		},
		{
			name:      "malformed json",
			stdout:    `not-valid-json`,
			wantCode:  adapter.QuotaFailFailed,
			wantStale: true,
		},
		{
			name:      "empty stdout",
			stdout:    "   ",
			wantCode:  adapter.QuotaFailFailed,
			wantStale: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := NewAntigravityDriver("").(*Driver)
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

	t.Run("preamble line before JSON still parses", func(t *testing.T) {
		d := NewAntigravityDriver("").(*Driver)
		d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
			return []byte("notice: checking account...\n{\"status\":\"SUCCESS\",\"command\":{\"name\":\"usage\",\"data\":{\"groups\":[]}}}\n"), "", nil
		}
		res, err := d.FetchQuotas(context.Background())
		if err != nil {
			t.Fatalf("expected preamble JSON to parse cleanly, got %v", err)
		}
		if len(res.Entries) != 1 || res.Entries[0].Windows == nil {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("missing binary returns QuotaFailMissingExecutable", func(t *testing.T) {
		missingBin := filepath.Join(t.TempDir(), "nonexistent-agy.exe")
		d := NewAntigravityDriver(missingBin).(*Driver)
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

func TestDroidAndOpenCodeQuotaUnsupportedWithZeroSpawns(t *testing.T) {
	cases := []struct {
		name        string
		driver      *Driver
		wantHint    string
	}{
		{
			name:     "Droid",
			driver:   NewDroidDriver("").(*Driver),
			wantHint: "/limits",
		},
		{
			name:     "OpenCode",
			driver:   NewOpenCodeDriver("").(*Driver),
			wantHint: "OpenCode Console",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.driver.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
				t.Fatalf("%s FetchQuotas must perform ZERO subprocess/runner calls", tc.name)
				return nil, "", nil
			}
			tc.driver.testSpawnAttempted = func(binary string, args []string) {
				t.Fatalf("%s FetchQuotas must perform ZERO subprocess spawns", tc.name)
			}

			_, err := tc.driver.FetchQuotas(context.Background())
			var qErr *adapter.QuotaError
			if !errors.As(err, &qErr) {
				t.Fatalf("expected *adapter.QuotaError, got %T: %v", err, err)
			}
			if qErr.Code != adapter.QuotaFailUnsupported {
				t.Fatalf("code = %q, want %q", qErr.Code, adapter.QuotaFailUnsupported)
			}
			if qErr.AllowsStale() {
				t.Fatal("QuotaFailUnsupported must not allow stale retention")
			}
			if !strings.Contains(err.Error(), tc.wantHint) {
				t.Fatalf("error %q does not mention %q", err.Error(), tc.wantHint)
			}

			fp, fpErr := tc.driver.QuotaContextFingerprint(context.Background())
			if fpErr != nil || len(fp) != 64 {
				t.Fatalf("QuotaContextFingerprint = (%q, %v), want 64-char hash", fp, fpErr)
			}
		})
	}
}
