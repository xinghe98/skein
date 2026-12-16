package acp

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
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

func TestOpenCodeQuotaUnsupportedWithZeroSpawns(t *testing.T) {
	d := NewOpenCodeDriver("").(*Driver)
	d.testQuotaRunner = func(ctx context.Context, bin string, args []string) ([]byte, string, error) {
		t.Fatalf("OpenCode FetchQuotas must perform ZERO subprocess/runner calls")
		return nil, "", nil
	}
	d.testSpawnAttempted = func(binary string, args []string) {
		t.Fatalf("OpenCode FetchQuotas must perform ZERO subprocess spawns")
	}

	_, err := d.FetchQuotas(context.Background())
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
	if !strings.Contains(err.Error(), "OpenCode Console") {
		t.Fatalf("error %q does not mention %q", err.Error(), "OpenCode Console")
	}

	fp, fpErr := d.QuotaContextFingerprint(context.Background())
	if fpErr != nil || len(fp) != 64 {
		t.Fatalf("QuotaContextFingerprint = (%q, %v), want 64-char hash", fp, fpErr)
	}
}

func makeTestDroidJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	headerBytes, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		t.Fatalf("marshal jwt header: %v", err)
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal jwt payload: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(headerBytes) + "." +
		base64.RawURLEncoding.EncodeToString(payloadBytes) + ".sig-placeholder"
}

func encryptTestDroidEnvelope(t *testing.T, key []byte, plaintext []byte) []byte {
	t.Helper()
	if len(key) != 32 {
		t.Fatalf("test key must be 32 bytes, got %d", len(key))
	}
	iv := make([]byte, 16)
	if _, err := rand.Read(iv); err != nil {
		t.Fatalf("rand iv: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, len(iv))
	if err != nil {
		t.Fatalf("NewGCMWithNonceSize: %v", err)
	}
	sealed := gcm.Seal(nil, iv, plaintext, nil)
	tagOffset := len(sealed) - 16
	ct := sealed[:tagOffset]
	tag := sealed[tagOffset:]
	return []byte(
		base64.StdEncoding.EncodeToString(iv) + ":" +
			base64.StdEncoding.EncodeToString(tag) + ":" +
			base64.StdEncoding.EncodeToString(ct),
	)
}

func makeDummyExecutable(t *testing.T, baseName string) string {
	t.Helper()
	name := baseName
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
		t.Fatalf("write dummy executable: %v", err)
	}
	return p
}

func TestDroidQuotaThrottleConstantsAndFingerprint(t *testing.T) {
	factoryDir := t.TempDir()
	fakeBin := makeDummyExecutable(t, "droid")
	d := NewDroidDriver(fakeBin).(*Driver)
	t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
		factoryDir: factoryDir,
	}))

	if got := d.QuotaFreshTTL(); got != 10*time.Minute {
		t.Fatalf("QuotaFreshTTL() = %v, want 10m", got)
	}
	if got := d.QuotaManualFloor(); got != 30*time.Second {
		t.Fatalf("QuotaManualFloor() = %v, want 30s", got)
	}
	if got := d.QuotaTimeout(); got != 12*time.Second {
		t.Fatalf("QuotaTimeout() = %v, want 12s", got)
	}

	fp1, err := d.QuotaContextFingerprint(context.Background())
	if err != nil || len(fp1) != 64 {
		t.Fatalf("QuotaContextFingerprint = (%q, %v), want 64-char hex", fp1, err)
	}
	fp2, err := d.QuotaContextFingerprint(context.Background())
	if err != nil || fp1 != fp2 {
		t.Fatalf("QuotaContextFingerprint not deterministic: %q vs %q (err=%v)", fp1, fp2, err)
	}

	// Creating auth.v2.keyring changes stat metadata and therefore fingerprint.
	authPath := filepath.Join(factoryDir, "auth.v2.keyring")
	if err := os.WriteFile(authPath, []byte("opaque-ciphertext"), 0o600); err != nil {
		t.Fatalf("write auth.v2.keyring: %v", err)
	}
	fp3, err := d.QuotaContextFingerprint(context.Background())
	if err != nil || fp3 == fp1 {
		t.Fatalf("expected fingerprint to change after auth.v2.keyring creation: before=%q after=%q err=%v", fp1, fp3, err)
	}

	// Changing FACTORY_DISABLE_KEYRING or FACTORY_API_URL changes fingerprint.
	t.Setenv("FACTORY_DISABLE_KEYRING", "1")
	fp4, err := d.QuotaContextFingerprint(context.Background())
	if err != nil || fp4 == fp3 {
		t.Fatalf("expected fingerprint to change after FACTORY_DISABLE_KEYRING change: before=%q after=%q err=%v", fp3, fp4, err)
	}
}

func TestDroidQuotaKeyringModeSuccessAndWindowMapping(t *testing.T) {
	t.Setenv("FACTORY_DISABLE_KEYRING", "")
	t.Setenv("FACTORY_API_URL", "")

	fixedNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	token := makeTestDroidJWT(t, map[string]any{
		"email":  "alice.smith@factory.ai",
		"org_id": "org_jwt_fallback",
		"exp":    fixedNow.Add(30 * time.Minute).Unix(),
	})

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}

	authJSON, err := json.Marshal(map[string]any{
		"access_token":           token,
		"refresh_token":          "super-secret-refresh-token-never-used",
		"active_organization_id": "org_active_123",
		"whoami": map[string]any{
			"isEnterprise":    true,
			"principalKind":   "user",
			"inferenceRegion": "us",
		},
	})
	if err != nil {
		t.Fatalf("marshal auth json: %v", err)
	}

	factoryDir := t.TempDir()
	authPath := filepath.Join(factoryDir, "auth.v2.keyring")
	if err := os.WriteFile(authPath, encryptTestDroidEnvelope(t, key, authJSON), 0o600); err != nil {
		t.Fatalf("write auth.v2.keyring: %v", err)
	}
	beforeStat, err := os.Stat(authPath)
	if err != nil {
		t.Fatalf("stat auth.v2.keyring: %v", err)
	}

	epochMsTarget := time.Date(2026, 12, 17, 15, 30, 0, 0, time.UTC)
	epochMsStrTarget := time.Date(2026, 12, 18, 8, 45, 0, 0, time.UTC)

	var (
		hitCount   atomic.Int32
		gotMethod  string
		gotPath    string
		gotAuth    string
		gotAccept  string
		gotOrgID   string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitCount.Add(1)
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		gotOrgID = r.Header.Get("X-Factory-Org-Id")

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"usesTokenRateLimitsBilling": true,
			"hasActiveSubscription": true,
			"limits": {
				"standard": {
					"fiveHour": { "usedPercent": 25.4, "windowEnd": null, "secondsRemaining": 3600 },
					"weekly":   { "usedPercent": 82, "windowEnd": "2026-12-19T01:03:29.900Z", "secondsRemaining": 222210 },
					"monthly":  { "usedPercent": 3, "windowEnd": ` + jsonInt64(epochMsTarget.UnixMilli()) + `, "secondsRemaining": 1604461 }
				},
				"core": {
					"fiveHour": { "usedPercent": 0, "windowEnd": null, "secondsRemaining": null },
					"weekly":   { "usedPercent": 100, "windowEnd": "` + jsonInt64(epochMsStrTarget.UnixMilli()) + `", "secondsRemaining": null },
					"monthly":  { "usedPercent": 12.5, "windowEnd": "2027-01-04T01:01:01Z", "secondsRemaining": 1604461 }
				}
			},
			"overagePreference": "droidCore",
			"canManageOverage": true,
			"extraUsageBalanceCents": 1250,
			"extraUsageAllowed": true
		}`))
	}))
	defer srv.Close()

	fakeBin := makeDummyExecutable(t, "droid")
	d := NewDroidDriver(fakeBin).(*Driver)
	t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
		factoryDir: factoryDir,
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		now:        func() time.Time { return fixedNow },
		keyReader: func(ctx context.Context) ([]byte, error) {
			cp := make([]byte, len(key))
			copy(cp, key)
			return cp, nil
		},
	}))

	expectedHash, err := d.QuotaContextFingerprint(context.Background())
	if err != nil {
		t.Fatalf("QuotaContextFingerprint: %v", err)
	}

	res, err := d.FetchQuotas(context.Background())
	if err != nil {
		t.Fatalf("FetchQuotas failed: %v", err)
	}

	if got := hitCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 HTTP request, got %d", got)
	}
	if gotMethod != http.MethodGet || gotPath != "/api/billing/limits" {
		t.Fatalf("unexpected HTTP request: %s %s", gotMethod, gotPath)
	}
	if gotAuth != "Bearer "+token {
		t.Fatalf("Authorization header mismatch")
	}
	if gotAccept != "application/json" {
		t.Fatalf("Accept header = %q, want application/json", gotAccept)
	}
	if gotOrgID != "org_active_123" {
		t.Fatalf("X-Factory-Org-Id = %q, want org_active_123", gotOrgID)
	}

	if res.ContextHash != expectedHash {
		t.Fatalf("ContextHash = %q, want %q", res.ContextHash, expectedHash)
	}
	if !res.FetchedAt.Equal(fixedNow) {
		t.Fatalf("FetchedAt = %v, want %v", res.FetchedAt, fixedNow)
	}
	if len(res.Entries) != 1 {
		t.Fatalf("len(Entries) = %d, want 1", len(res.Entries))
	}

	entry := res.Entries[0]
	if entry.ID != "droid" ||
		entry.Harness != protocol.HarnessDroid ||
		entry.DisplayName != "Droid" ||
		entry.Brand != protocol.BrandDroid ||
		entry.AccountLabel != "a***@factory.ai" ||
		entry.Plan != "Enterprise" ||
		entry.Status != protocol.QuotaStatusReady ||
		entry.Source != protocol.QuotaSourceDroidLimits ||
		entry.CreditsBalance != "$12.50" {
		t.Fatalf("unexpected Droid entry header: %+v", entry)
	}
	if entry.FetchedAt == nil || !entry.FetchedAt.Equal(fixedNow) {
		t.Fatalf("entry.FetchedAt = %v, want %v", entry.FetchedAt, fixedNow)
	}
	if len(entry.Windows) != 6 {
		t.Fatalf("len(Windows) = %d, want 6: %+v", len(entry.Windows), entry.Windows)
	}

	// Standard 5h (secondsRemaining fallback)
	w0 := entry.Windows[0]
	if w0.ID != "standard-5h" || w0.Group != "Standard" || w0.Label != "5h" ||
		w0.WindowKind != protocol.QuotaWindowKind5H || w0.DurationMinutes != 300 ||
		!w0.HasPercent || w0.UsedPercent != 25.4 || w0.RemainingPercent != 74.6 ||
		w0.Status != protocol.QuotaWindowOK {
		t.Fatalf("standard-5h mismatch: %+v", w0)
	}
	if want := fixedNow.Add(3600 * time.Second); w0.ResetsAt == nil || !w0.ResetsAt.Equal(want) {
		t.Fatalf("standard-5h ResetsAt = %v, want %v", w0.ResetsAt, want)
	}

	// Standard weekly (RFC3339Nano, warning >= 80%)
	w1 := entry.Windows[1]
	if w1.ID != "standard-weekly" || w1.Group != "Standard" || w1.Label != "Weekly" ||
		w1.WindowKind != protocol.QuotaWindowKindWeekly || w1.DurationMinutes != 10080 ||
		w1.UsedPercent != 82 || w1.RemainingPercent != 18 || w1.Status != protocol.QuotaWindowWarning {
		t.Fatalf("standard-weekly mismatch: %+v", w1)
	}
	wantW1Reset := time.Date(2026, 12, 19, 1, 3, 29, 900000000, time.UTC)
	if w1.ResetsAt == nil || !w1.ResetsAt.Equal(wantW1Reset) {
		t.Fatalf("standard-weekly ResetsAt = %v, want %v", w1.ResetsAt, wantW1Reset)
	}

	// Standard monthly (epoch ms number)
	w2 := entry.Windows[2]
	if w2.ID != "standard-monthly" || w2.Group != "Standard" || w2.Label != "Monthly" ||
		w2.WindowKind != protocol.QuotaWindowKindMonthly || w2.DurationMinutes != 43200 ||
		w2.UsedPercent != 3 || w2.RemainingPercent != 97 || w2.Status != protocol.QuotaWindowOK {
		t.Fatalf("standard-monthly mismatch: %+v", w2)
	}
	if w2.ResetsAt == nil || !w2.ResetsAt.Equal(epochMsTarget) {
		t.Fatalf("standard-monthly ResetsAt = %v, want %v", w2.ResetsAt, epochMsTarget)
	}

	// Core 5h (null windowEnd & null secondsRemaining -> nil ResetsAt)
	w3 := entry.Windows[3]
	if w3.ID != "core-5h" || w3.Group != "Droid Core" || w3.Label != "5h" ||
		w3.UsedPercent != 0 || w3.RemainingPercent != 100 || w3.ResetsAt != nil || w3.Status != protocol.QuotaWindowOK {
		t.Fatalf("core-5h mismatch: %+v", w3)
	}

	// Core weekly (epoch ms string, exhausted)
	w4 := entry.Windows[4]
	if w4.ID != "core-weekly" || w4.Group != "Droid Core" || w4.Label != "Weekly" ||
		w4.UsedPercent != 100 || w4.RemainingPercent != 0 || w4.Status != protocol.QuotaWindowExhausted {
		t.Fatalf("core-weekly mismatch: %+v", w4)
	}
	if w4.ResetsAt == nil || !w4.ResetsAt.Equal(epochMsStrTarget) {
		t.Fatalf("core-weekly ResetsAt = %v, want %v", w4.ResetsAt, epochMsStrTarget)
	}

	// Core monthly (RFC3339 without fractional seconds)
	w5 := entry.Windows[5]
	if w5.ID != "core-monthly" || w5.Group != "Droid Core" || w5.Label != "Monthly" ||
		w5.UsedPercent != 12.5 || w5.RemainingPercent != 87.5 || w5.Status != protocol.QuotaWindowOK {
		t.Fatalf("core-monthly mismatch: %+v", w5)
	}
	wantW5Reset := time.Date(2027, 1, 4, 1, 1, 1, 0, time.UTC)
	if w5.ResetsAt == nil || !w5.ResetsAt.Equal(wantW5Reset) {
		t.Fatalf("core-monthly ResetsAt = %v, want %v", w5.ResetsAt, wantW5Reset)
	}

	// Strictly read-only: verify ~/.factory directory was not modified.
	afterStat, err := os.Stat(authPath)
	if err != nil {
		t.Fatalf("stat after: %v", err)
	}
	if afterStat.Size() != beforeStat.Size() || !afterStat.ModTime().Equal(beforeStat.ModTime()) {
		t.Fatalf("FetchQuotas mutated auth.v2.keyring metadata")
	}
	dirEntries, err := os.ReadDir(factoryDir)
	if err != nil || len(dirEntries) != 1 {
		t.Fatalf("FetchQuotas wrote unexpected files into factoryDir: %+v (err=%v)", dirEntries, err)
	}
}

func TestDroidQuotaFileFallbackWhenKeyringDisabled(t *testing.T) {
	t.Setenv("FACTORY_DISABLE_KEYRING", "true")
	t.Setenv("FACTORY_API_URL", "")

	fixedNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	token := makeTestDroidJWT(t, map[string]any{
		"email":  "bob@example.com",
		"org_id": "org_from_jwt",
		"exp":    fixedNow.Add(15 * time.Minute).Unix(),
	})

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(0xA0 + i)
	}
	authJSON, _ := json.Marshal(map[string]any{
		"accessToken": token,
		"whoami": map[string]any{
			"isEnterprise": false,
		},
	})

	factoryDir := t.TempDir()
	// Put both files present; FACTORY_DISABLE_KEYRING=true must read auth.v2.file + auth.v2.key first without calling keyReader.
	if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.file"), encryptTestDroidEnvelope(t, key, authJSON), 0o600); err != nil {
		t.Fatalf("write auth.v2.file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.key"), []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0o600); err != nil {
		t.Fatalf("write auth.v2.key: %v", err)
	}
	if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.keyring"), []byte("unreadable-if-keyring-used"), 0o600); err != nil {
		t.Fatalf("write auth.v2.keyring: %v", err)
	}

	var gotOrgID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotOrgID = r.Header.Get("X-Factory-Org-Id")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"limits":{"standard":{"fiveHour":{"usedPercent":15,"windowEnd":null,"secondsRemaining":null}}},"extraUsageBalanceCents":0}`))
	}))
	defer srv.Close()

	var keyringCalls atomic.Int32
	d := NewDroidDriver(makeDummyExecutable(t, "droid")).(*Driver)
	t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
		factoryDir: factoryDir,
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		now:        func() time.Time { return fixedNow },
		keyReader: func(ctx context.Context) ([]byte, error) {
			keyringCalls.Add(1)
			return nil, errors.New("keyring should not be called")
		},
	}))

	res, err := d.FetchQuotas(context.Background())
	if err != nil {
		t.Fatalf("FetchQuotas file fallback failed: %v", err)
	}
	if keyringCalls.Load() != 0 {
		t.Fatalf("expected 0 OS keyring calls when FACTORY_DISABLE_KEYRING=true, got %d", keyringCalls.Load())
	}
	if gotOrgID != "org_from_jwt" {
		t.Fatalf("X-Factory-Org-Id = %q, want org_from_jwt", gotOrgID)
	}
	entry := res.Entries[0]
	if entry.AccountLabel != "b***@example.com" || entry.Plan != "" || entry.CreditsBalance != "" {
		t.Fatalf("unexpected non-enterprise entry metadata: %+v", entry)
	}
	if len(entry.Windows) != 1 || entry.Windows[0].ID != "standard-5h" || entry.Windows[0].UsedPercent != 15 {
		t.Fatalf("unexpected windows: %+v", entry.Windows)
	}
}

func TestDroidQuotaKeyringFallsBackToFileWhenKeyringLookupFails(t *testing.T) {
	t.Setenv("FACTORY_DISABLE_KEYRING", "")
	t.Setenv("FACTORY_API_URL", "")

	fixedNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	token := makeTestDroidJWT(t, map[string]any{
		"email": "fallback@example.com",
		"exp":   fixedNow.Add(20 * time.Minute).Unix(),
	})

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(0x55 + i)
	}
	authJSON, _ := json.Marshal(map[string]any{"access_token": token})

	factoryDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.keyring"), []byte("keyring-encrypted-blob"), 0o600); err != nil {
		t.Fatalf("write auth.v2.keyring: %v", err)
	}
	if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.file"), encryptTestDroidEnvelope(t, key, authJSON), 0o600); err != nil {
		t.Fatalf("write auth.v2.file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.key"), []byte(hex.EncodeToString(key)), 0o600); err != nil {
		t.Fatalf("write auth.v2.key: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"limits":{"standard":{"weekly":{"usedPercent":42,"windowEnd":null,"secondsRemaining":600}}}}`))
	}))
	defer srv.Close()

	var keyringCalls atomic.Int32
	d := NewDroidDriver(makeDummyExecutable(t, "droid")).(*Driver)
	t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
		factoryDir: factoryDir,
		baseURL:    srv.URL,
		httpClient: srv.Client(),
		now:        func() time.Time { return fixedNow },
		keyReader: func(ctx context.Context) ([]byte, error) {
			keyringCalls.Add(1)
			return nil, errDroidKeyringNotFound
		},
	}))

	res, err := d.FetchQuotas(context.Background())
	if err != nil {
		t.Fatalf("expected fallback to auth.v2.file to succeed, got %v", err)
	}
	if keyringCalls.Load() != 1 {
		t.Fatalf("expected keyring to be attempted once before file fallback, got %d", keyringCalls.Load())
	}
	if len(res.Entries) != 1 || len(res.Entries[0].Windows) != 1 || res.Entries[0].Windows[0].UsedPercent != 42 {
		t.Fatalf("unexpected fallback result: %+v", res.Entries)
	}
}

func TestDroidQuotaExpiredJWTReturnsAuthRequiredWithZeroHTTPRequests(t *testing.T) {
	t.Setenv("FACTORY_DISABLE_KEYRING", "")
	fixedNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		exp  int64
	}{
		{name: "expired in past", exp: fixedNow.Add(-5 * time.Minute).Unix()},
		{name: "within 30s leeway", exp: fixedNow.Add(15 * time.Second).Unix()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			token := makeTestDroidJWT(t, map[string]any{
				"email": "expired@example.com",
				"exp":   tc.exp,
			})
			key := make([]byte, 32)
			for i := range key {
				key[i] = byte(i + 7)
			}
			authJSON, _ := json.Marshal(map[string]any{"access_token": token})

			factoryDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.keyring"), encryptTestDroidEnvelope(t, key, authJSON), 0o600); err != nil {
				t.Fatalf("write auth.v2.keyring: %v", err)
			}

			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			d := NewDroidDriver(makeDummyExecutable(t, "droid")).(*Driver)
			t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
				factoryDir: factoryDir,
				baseURL:    srv.URL,
				httpClient: srv.Client(),
				now:        func() time.Time { return fixedNow },
				keyReader: func(ctx context.Context) ([]byte, error) {
					cp := make([]byte, len(key))
					copy(cp, key)
					return cp, nil
				},
			}))

			_, err := d.FetchQuotas(context.Background())
			if hits.Load() != 0 {
				t.Fatalf("expired JWT MUST make 0 HTTP requests, got %d", hits.Load())
			}
			var qErr *adapter.QuotaError
			if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailAuthRequired {
				t.Fatalf("expected QuotaFailAuthRequired, got %v", err)
			}
			if qErr.AllowsStale() {
				t.Fatal("QuotaFailAuthRequired must not allow stale retention")
			}
			if strings.Contains(err.Error(), token) {
				t.Fatal("error message leaked access token")
			}
		})
	}
}

func TestDroidQuotaMissingAuthAndMissingBinary(t *testing.T) {
	t.Run("missing auth files with installed binary returns QuotaFailAuthRequired", func(t *testing.T) {
		factoryDir := t.TempDir()
		d := NewDroidDriver(makeDummyExecutable(t, "droid")).(*Driver)
		t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
			factoryDir: factoryDir,
		}))

		_, err := d.FetchQuotas(context.Background())
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailAuthRequired {
			t.Fatalf("expected QuotaFailAuthRequired, got %v", err)
		}
		if qErr.AllowsStale() {
			t.Fatal("QuotaFailAuthRequired must invalidate stale cache")
		}
	})

	t.Run("missing auth files and missing binary returns QuotaFailMissingExecutable", func(t *testing.T) {
		factoryDir := t.TempDir()
		missingBin := filepath.Join(t.TempDir(), "nonexistent-droid.exe")
		d := NewDroidDriver(missingBin).(*Driver)
		t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
			factoryDir: factoryDir,
		}))

		_, err := d.FetchQuotas(context.Background())
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailMissingExecutable {
			t.Fatalf("expected QuotaFailMissingExecutable, got %v", err)
		}
		if qErr.AllowsStale() {
			t.Fatal("QuotaFailMissingExecutable must invalidate stale cache")
		}
	})

	t.Run("empty access_token in auth file returns QuotaFailAuthRequired", func(t *testing.T) {
		key := make([]byte, 32)
		factoryDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.keyring"), encryptTestDroidEnvelope(t, key, []byte(`{"access_token":""}`)), 0o600); err != nil {
			t.Fatalf("write auth.v2.keyring: %v", err)
		}
		d := NewDroidDriver(filepath.Join(t.TempDir(), "nonexistent-droid.exe")).(*Driver)
		t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
			factoryDir: factoryDir,
			keyReader: func(ctx context.Context) ([]byte, error) {
				cp := make([]byte, len(key))
				copy(cp, key)
				return cp, nil
			},
		}))

		_, err := d.FetchQuotas(context.Background())
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailAuthRequired {
			t.Fatalf("expected QuotaFailAuthRequired for empty access_token, got %v", err)
		}
	})
}

func TestDroidQuotaHTTPStatusMappingAndNoSecretLeak(t *testing.T) {
	t.Setenv("FACTORY_DISABLE_KEYRING", "")
	fixedNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	token := makeTestDroidJWT(t, map[string]any{
		"email": "secret-check@factory.ai",
		"exp":   fixedNow.Add(1 * time.Hour).Unix(),
	})

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 33)
	}
	authJSON, _ := json.Marshal(map[string]any{"access_token": token})

	cases := []struct {
		name      string
		status    int
		body      string
		wantCode  adapter.QuotaFetchCode
		wantStale bool
	}{
		{
			name:      "HTTP 401 unauthorized",
			status:    http.StatusUnauthorized,
			body:      `{"error":"unauthorized","echo":"` + token + `"}`,
			wantCode:  adapter.QuotaFailAuthRequired,
			wantStale: false,
		},
		{
			name:      "HTTP 403 forbidden",
			status:    http.StatusForbidden,
			body:      `<html><body>Forbidden ` + token + `</body></html>`,
			wantCode:  adapter.QuotaFailAuthRequired,
			wantStale: false,
		},
		{
			name:      "HTTP 429 rate limited",
			status:    http.StatusTooManyRequests,
			body:      `{"error":"rate_limited","token":"` + token + `"}`,
			wantCode:  adapter.QuotaFailTransient,
			wantStale: true,
		},
		{
			name:      "HTTP 500 internal error without raw HTML dump",
			status:    http.StatusInternalServerError,
			body:      `<!DOCTYPE html><html><body>500 Internal Server Error ` + token + `</body></html>`,
			wantCode:  adapter.QuotaFailFailed,
			wantStale: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			factoryDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.keyring"), encryptTestDroidEnvelope(t, key, authJSON), 0o600); err != nil {
				t.Fatalf("write auth.v2.keyring: %v", err)
			}

			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			d := NewDroidDriver(makeDummyExecutable(t, "droid")).(*Driver)
			t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
				factoryDir: factoryDir,
				baseURL:    srv.URL,
				httpClient: srv.Client(),
				now:        func() time.Time { return fixedNow },
				keyReader: func(ctx context.Context) ([]byte, error) {
					cp := make([]byte, len(key))
					copy(cp, key)
					return cp, nil
				},
			}))

			_, err := d.FetchQuotas(context.Background())
			if hits.Load() != 1 {
				t.Fatalf("expected exactly 1 HTTP request (never calling refresh), got %d", hits.Load())
			}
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
			if strings.Contains(err.Error(), token) {
				t.Fatalf("error leaked access token: %q", err.Error())
			}
			if strings.Contains(err.Error(), "<html") || strings.Contains(err.Error(), "<!DOCTYPE") {
				t.Fatalf("error dumped raw HTML: %q", err.Error())
			}
		})
	}

	t.Run("transport error containing access token is redacted", func(t *testing.T) {
		factoryDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(factoryDir, "auth.v2.keyring"), encryptTestDroidEnvelope(t, key, authJSON), 0o600); err != nil {
			t.Fatalf("write auth.v2.keyring: %v", err)
		}
		client := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return nil, errors.New("dial error echoing secret " + token)
			}),
		}
		d := NewDroidDriver(makeDummyExecutable(t, "droid")).(*Driver)
		t.Cleanup(d.setDroidTestHooks(&droidQuotaTestHooks{
			factoryDir: factoryDir,
			baseURL:    "https://api.factory.ai",
			httpClient: client,
			now:        func() time.Time { return fixedNow },
			keyReader: func(ctx context.Context) ([]byte, error) {
				cp := make([]byte, len(key))
				copy(cp, key)
				return cp, nil
			},
		}))

		_, err := d.FetchQuotas(context.Background())
		var qErr *adapter.QuotaError
		if !errors.As(err, &qErr) || qErr.Code != adapter.QuotaFailTransient {
			t.Fatalf("expected QuotaFailTransient, got %v", err)
		}
		if strings.Contains(err.Error(), token) {
			t.Fatalf("transport error leaked access token: %q", err.Error())
		}
	})
}

func TestDroidResolveAPIBaseURL(t *testing.T) {
	cases := []struct {
		name        string
		testBaseURL string
		envBaseURL  string
		whoami      *droidWhoami
		want        string
	}{
		{
			name: "default US endpoint",
			want: "https://api.factory.ai",
		},
		{
			name:   "EU inferenceRegion",
			whoami: &droidWhoami{InferenceRegion: "eu"},
			want:   "https://api.eu.factory.ai",
		},
		{
			name:   "EU inferenceRegion case-insensitive",
			whoami: &droidWhoami{InferenceRegion: "EU"},
			want:   "https://api.eu.factory.ai",
		},
		{
			name:   "premBaseHostV2 inference edge host ignored for billing limits (global)",
			whoami: &droidWhoami{InferenceRegion: "global", PremBaseHostV2: "https://prem.factory.ai"},
			want:   "https://api.factory.ai",
		},
		{
			name:   "premBaseHostV2 inference edge host does not override EU billing base",
			whoami: &droidWhoami{InferenceRegion: "eu", PremBaseHostV2: "https://prem.factory.ai"},
			want:   "https://api.eu.factory.ai",
		},
		{
			name:       "FACTORY_API_URL https overrides whoami",
			envBaseURL: "https://override.factory.ai/",
			whoami:     &droidWhoami{InferenceRegion: "eu", PremBaseHostV2: "https://prem.factory.ai"},
			want:       "https://override.factory.ai",
		},
		{
			name:       "FACTORY_API_URL insecure http ignored",
			envBaseURL: "http://insecure.local",
			whoami:     &droidWhoami{InferenceRegion: "eu"},
			want:       "https://api.eu.factory.ai",
		},
		{
			name:        "test hook baseURL takes highest priority",
			testBaseURL: "http://127.0.0.1:45678/",
			envBaseURL:  "https://override.factory.ai",
			whoami:      &droidWhoami{PremBaseHostV2: "prem.acme.factory.ai"},
			want:        "http://127.0.0.1:45678",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveDroidAPIBaseURL(tc.testBaseURL, tc.envBaseURL, tc.whoami); got != tc.want {
				t.Fatalf("resolveDroidAPIBaseURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDecodeDroidEncryptionKeyFormats(t *testing.T) {
	want := make([]byte, 32)
	for i := range want {
		want[i] = byte(0x11 + i*3)
	}
	b64 := base64.StdEncoding.EncodeToString(want)
	hexKey := hex.EncodeToString(want)
	macHexOfB64 := hex.EncodeToString([]byte(b64))

	utf16LE := func(s string, nul bool) []byte {
		out := make([]byte, 0, len(s)*2+2)
		for i := 0; i < len(s); i++ {
			var buf [2]byte
			binary.LittleEndian.PutUint16(buf[:], uint16(s[i]))
			out = append(out, buf[:]...)
		}
		if nul {
			out = append(out, 0, 0)
		}
		return out
	}

	cases := []struct {
		name string
		raw  []byte
	}{
		{name: "raw 32 bytes", raw: want},
		{name: "ASCII base64 with CRLF", raw: []byte("  " + b64 + "\r\n")},
		{name: "64-char hex", raw: []byte(hexKey + "\n")},
		{name: "UTF-16LE base64", raw: utf16LE(b64, false)},
		{name: "UTF-16LE base64 with NUL", raw: utf16LE(b64, true)},
		{name: "macOS hex-encoded ASCII base64", raw: []byte(macHexOfB64 + "\n")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeDroidEncryptionKey(tc.raw)
			if err != nil {
				t.Fatalf("decodeDroidEncryptionKey failed: %v", err)
			}
			defer clear(got)
			if !slices.Equal(got, want) {
				t.Fatalf("decoded key mismatch")
			}
		})
	}

	t.Run("invalid key never leaks raw input in error", func(t *testing.T) {
		secretGarbage := "super-secret-invalid-key-material-xyz"
		_, err := decodeDroidEncryptionKey([]byte(secretGarbage))
		if err == nil {
			t.Fatal("expected error for invalid key")
		}
		if strings.Contains(err.Error(), secretGarbage) {
			t.Fatalf("error leaked invalid key input: %q", err.Error())
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func jsonInt64(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
