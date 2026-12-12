package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestUsageRecordIdempotencyAndSanitization(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer func() { _ = st.Close() }()

	// Empty session_id must be rejected with RPC invalid params.
	err = st.RecordUsage(ctx, store.UsageRecord{
		SessionID:   "   ",
		InputTokens: 100,
	})
	var rpcErr *protocol.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrInvalidParams {
		t.Fatalf("expected ErrInvalidParams for blank session_id, got %v", err)
	}

	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	// 1. Codex record with duplicate EventSeq=100 -> inserted once, never double-counted.
	codexRec := store.UsageRecord{
		EventSeq:        100,
		SessionID:       "sess_codex",
		TurnID:          "turn_1",
		ProjectID:       "proj_1",
		ProjectName:     "skein",
		SessionTitle:    "Codex Session",
		Harness:         protocol.HarnessCodex,
		Model:           "gpt-5.3-codex",
		StopReason:      "end_turn",
		InputTokens:     2100,
		OutputTokens:    450,
		ReasoningTokens: 120,
		CachedTokens:    900,
		CreatedAt:       now.Add(-5 * time.Minute),
	}
	if err := st.RecordUsage(ctx, codexRec); err != nil {
		t.Fatalf("RecordUsage first codex: %v", err)
	}
	if err := st.RecordUsage(ctx, codexRec); err != nil {
		t.Fatalf("RecordUsage duplicate EventSeq should be idempotent, got %v", err)
	}

	// 2. Two records with EventSeq=0 (nullable) must BOTH persist without colliding on UNIQUE(event_seq).
	// Include negative inputs & NaN cost to confirm sanitization to 0.
	if err := st.RecordUsage(ctx, store.UsageRecord{
		EventSeq:        0,
		SessionID:       "sess_omp",
		TurnID:          "turn_null_1",
		ProjectID:       "proj_1",
		ProjectName:     "skein",
		SessionTitle:    "OMP Session",
		Harness:         protocol.HarnessOMP,
		Model:           "anthropic/claude-sonnet-4-5",
		InputTokens:     -500, // sanitized to 0
		OutputTokens:    1000,
		ReasoningTokens: -50, // sanitized to 0
		CostUSD:         math.NaN(),
		DurationMs:      -10,
		CreatedAt:       now.Add(-4 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordUsage null EventSeq #1: %v", err)
	}
	if err := st.RecordUsage(ctx, store.UsageRecord{
		EventSeq:    0,
		SessionID:   "sess_omp",
		TurnID:      "turn_null_2",
		ProjectID:   "proj_1",
		ProjectName: "skein",
		Harness:     protocol.HarnessOMP,
		Model:       "anthropic/claude-sonnet-4-5",
		InputTokens: 1000,
		CostUSD:     0.05, // reported cost takes precedence even when CostSource == ""
		CreatedAt:   now.Add(-3 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordUsage null EventSeq #2: %v", err)
	}

	// 3. Unknown local model with tokens -> cost_source="unknown" & UnpricedTurns=1.
	if err := st.RecordUsage(ctx, store.UsageRecord{
		EventSeq:     101,
		SessionID:    "sess_local",
		TurnID:       "turn_local",
		ProjectID:    "proj_1",
		ProjectName:  "skein",
		SessionTitle: "Local Model",
		Harness:      protocol.HarnessOpenCode,
		Model:        "ollama/qwen-local-custom",
		InputTokens:  800,
		OutputTokens: 200,
		CreatedAt:    now.Add(-2 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordUsage unknown local model: %v", err)
	}

	summary, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range: protocol.UsageRangeToday,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary: %v", err)
	}

	if summary.Totals.Turns != 4 {
		t.Fatalf("Totals.Turns = %d, want 4 (duplicate EventSeq must not double-count, dual NULL EventSeq must both count)", summary.Totals.Turns)
	}
	if summary.Totals.Sessions != 3 {
		t.Fatalf("Totals.Sessions = %d, want 3", summary.Totals.Sessions)
	}
	// Total tokens: codex=2550 (2100+450; cached/reasoning already inside in/out) + omp#1=1000 + omp#2=1000 + local=1000 = 5550
	if summary.Totals.TotalTokens != 5550 {
		t.Fatalf("Totals.TotalTokens = %d, want 5550", summary.Totals.TotalTokens)
	}
	if summary.Totals.UnpricedTurns != 1 {
		t.Fatalf("Totals.UnpricedTurns = %d, want 1", summary.Totals.UnpricedTurns)
	}
	// OMP claude-sonnet-4-5 had one estimated ($0.015) and one reported ($0.05) -> CostSource = "mixed"
	var foundMixed bool
	for _, m := range summary.ByModel {
		if m.Model == "anthropic/claude-sonnet-4-5" && m.Harness == protocol.HarnessOMP {
			foundMixed = true
			if m.CostSource != protocol.UsageCostSourceMixed {
				t.Fatalf("OMP sonnet CostSource = %q, want %q", m.CostSource, protocol.UsageCostSourceMixed)
			}
			if math.Abs(m.CostUSD-0.065) > 1e-6 {
				t.Fatalf("OMP sonnet CostUSD = %.6f, want 0.065", m.CostUSD)
			}
		}
	}
	if !foundMixed {
		t.Fatalf("expected anthropic/claude-sonnet-4-5 in ByModel: %+v", summary.ByModel)
	}
}

func TestQueryUsageSummaryRangesTimezoneFiltersAndBreakdowns(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer func() { _ = st.Close() }()

	// Empty DB check: non-nil slices and proper JSON serialization (`[]`, never `null`).
	now := time.Date(2026, 12, 11, 16, 30, 0, 0, time.UTC) // 2026-12-12 00:30:00 +08:00
	emptyRes, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRangeAll,
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("empty QueryUsageSummary: %v", err)
	}
	if emptyRes.ByModel == nil || emptyRes.ByHarness == nil || emptyRes.ByProject == nil || emptyRes.Daily == nil || emptyRes.RecentSessions == nil {
		t.Fatalf("expected non-nil empty slices, got %+v", emptyRes)
	}
	rawJSON, err := json.Marshal(emptyRes)
	if err != nil {
		t.Fatalf("marshal empty summary: %v", err)
	}
	if strings.Contains(string(rawJSON), ":null") {
		t.Fatalf("expected no null slices in JSON, got %s", string(rawJSON))
	}

	// Validation checks: invalid range & invalid harness return RPC invalid params.
	if _, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{Range: "14d"}, now); err == nil {
		t.Fatal("expected error for invalid usage range")
	}
	var rpcErr *protocol.RPCError
	_, err = st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{Harness: "not-a-harness"}, now)
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode != protocol.ErrInvalidParams {
		t.Fatalf("expected ErrInvalidParams for invalid harness, got %v", err)
	}

	// Seed records spanning local UTC+8 (+480) midnight boundary and multiple windows.
	// Local "today" in UTC+8 is 2026-12-12 (starts 2026-12-11 16:00:00 UTC).
	records := []store.UsageRecord{
		// A: 2026-12-12 00:15:00 +08:00 -> TODAY (Codex, estimated)
		{
			EventSeq:        1,
			SessionID:       "sess_1",
			ProjectID:       "proj_alpha",
			ProjectName:     "alpha",
			SessionTitle:    "Alpha Thread",
			Harness:         protocol.HarnessCodex,
			Model:           "gpt-5.3-codex",
			InputTokens:     2100, // includes 900 cached -> uncached=1200, denom=2100
			OutputTokens:    450,
			ReasoningTokens: 120,
			CachedTokens:    900,
			CreatedAt:       time.Date(2026, 12, 11, 16, 15, 0, 0, time.UTC),
		},
		// B: 2026-12-12 00:25:00 +08:00 -> TODAY, same session switches harness/model to OMP (reported)
		{
			EventSeq:         2,
			SessionID:        "sess_1",
			ProjectID:        "proj_alpha",
			ProjectName:      "alpha",
			SessionTitle:     "Alpha Thread",
			Harness:          protocol.HarnessOMP,
			Model:            "anthropic/claude-sonnet-4-5",
			InputTokens:      1000, // excludes cached & cache_write -> denom=1000+4000+1500=6500
			OutputTokens:     500,
			ReasoningTokens:  200,
			CachedTokens:     4000,
			CacheWriteTokens: 1500,
			CostUSD:          0.0425,
			CostSource:       protocol.UsageCostSourceReported,
			CreatedAt:        time.Date(2026, 12, 11, 16, 25, 0, 0, time.UTC),
		},
		// C: 2026-12-11 23:45:00 +08:00 -> YESTERDAY in UTC+8 (excluded from today, included in 7d)
		{
			EventSeq:     3,
			SessionID:    "sess_2",
			ProjectID:    "proj_beta",
			ProjectName:  "beta",
			SessionTitle: "Beta Thread",
			Harness:      protocol.HarnessOpenCode,
			Model:        "openrouter/google/gemini-2.5-pro",
			InputTokens:  5000,
			OutputTokens: 1000,
			CreatedAt:    time.Date(2026, 12, 11, 15, 45, 0, 0, time.UTC),
		},
		// D: 2026-12-06 10:00:00 +08:00 -> 6 days before 2026-12-12 (inclusive boundary of 7d)
		{
			EventSeq:     4,
			SessionID:    "sess_3",
			ProjectID:    "proj_beta",
			ProjectName:  "beta",
			SessionTitle: "Boundary 7d",
			Harness:      protocol.HarnessAntigravity,
			Model:        "gemini-3-pro",
			InputTokens:  2000,
			OutputTokens: 500,
			CreatedAt:    time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC),
		},
		// E: 2026-12-05 23:00:00 +08:00 -> 7 days before 2026-12-12 (excluded from 7d, included in 30d)
		{
			EventSeq:     5,
			SessionID:    "sess_4",
			ProjectID:    "proj_alpha",
			ProjectName:  "alpha",
			SessionTitle: "Outside 7d Inside 30d",
			Harness:      protocol.HarnessCodex,
			Model:        "gpt-5.3-codex",
			InputTokens:  3000,
			OutputTokens: 1000,
			CreatedAt:    time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
		},
		// F: 2026-10-01 12:00:00 +08:00 -> 72 days ago (excluded from 30d, included in all; dense span = 73 <= 90)
		{
			EventSeq:     6,
			SessionID:    "sess_5",
			ProjectID:    "proj_legacy",
			ProjectName:  "legacy",
			SessionTitle: "Old All-Time",
			Harness:      protocol.HarnessOpenCode,
			Model:        "ollama/custom-7b",
			InputTokens:  1000,
			OutputTokens: 200,
			CreatedAt:    time.Date(2026, 10, 1, 4, 0, 0, 0, time.UTC),
		},
		// G: future record after `now` -> excluded from all queries anchored at `now`
		{
			EventSeq:     7,
			SessionID:    "sess_future",
			ProjectID:    "proj_alpha",
			ProjectName:  "alpha",
			SessionTitle: "Future",
			Harness:      protocol.HarnessCodex,
			Model:        "gpt-5.3-codex",
			InputTokens:  99999,
			OutputTokens: 99999,
			CreatedAt:    now.Add(10 * time.Minute),
		},
	}
	for _, rec := range records {
		if err := st.RecordUsage(ctx, rec); err != nil {
			t.Fatalf("RecordUsage seq=%d: %v", rec.EventSeq, err)
		}
	}

	// 1. TODAY in UTC+8 (+480): only A & B (both on 2026-12-12 +08:00)
	todayRes, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRangeToday,
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(today): %v", err)
	}
	wantTodayFrom := time.Date(2026, 12, 11, 16, 0, 0, 0, time.UTC)
	if todayRes.From == nil || !todayRes.From.Equal(wantTodayFrom) {
		t.Fatalf("today From = %v, want %v", todayRes.From, wantTodayFrom)
	}
	if todayRes.Totals.Turns != 2 || todayRes.Totals.Sessions != 1 {
		t.Fatalf("today Totals turns/sessions = %d/%d, want 2/1", todayRes.Totals.Turns, todayRes.Totals.Sessions)
	}
	// Weighted CacheHitRate across Codex (900/2100) + OMP (4000/6500) = 4900/8600
	wantCacheRate := 4900.0 / 8600.0
	if math.Abs(todayRes.Totals.CacheHitRate-wantCacheRate) > 1e-6 {
		t.Fatalf("today CacheHitRate = %.8f, want %.8f", todayRes.Totals.CacheHitRate, wantCacheRate)
	}
	if math.Abs(todayRes.Totals.ReportedCostUSD-0.0425) > 1e-6 {
		t.Fatalf("today ReportedCostUSD = %.6f, want 0.0425", todayRes.Totals.ReportedCostUSD)
	}
	wantCodexEst := math.Round(((1200*1.75+900*0.175+450*14.0)/1_000_000.0)*1_000_000) / 1_000_000
	if math.Abs(todayRes.Totals.EstimatedCostUSD-wantCodexEst) > 1e-6 {
		t.Fatalf("today EstimatedCostUSD = %.6f, want %.6f", todayRes.Totals.EstimatedCostUSD, wantCodexEst)
	}
	if len(todayRes.Daily) != 1 || todayRes.Daily[0].Date != "2026-12-12" || todayRes.Daily[0].Turns != 2 {
		t.Fatalf("today Daily = %+v, want 1 bucket for 2026-12-12 with 2 turns", todayRes.Daily)
	}
	// ByModel sorted by CostUSD DESC: OMP sonnet ($0.0425) first, Codex ($0.008558) second.
	if len(todayRes.ByModel) != 2 ||
		todayRes.ByModel[0].Model != "anthropic/claude-sonnet-4-5" ||
		todayRes.ByModel[0].Brand != protocol.BrandAnthropic ||
		todayRes.ByModel[1].Model != "gpt-5.3-codex" ||
		todayRes.ByModel[1].Brand != protocol.BrandOpenAI {
		t.Fatalf("today ByModel mismatch: %+v", todayRes.ByModel)
	}
	if math.Abs((todayRes.ByModel[0].TokenShare+todayRes.ByModel[1].TokenShare)-1.0) > 1e-6 {
		t.Fatalf("ByModel TokenShare sum = %.6f, want 1.0", todayRes.ByModel[0].TokenShare+todayRes.ByModel[1].TokenShare)
	}
	if math.Abs((todayRes.ByModel[0].CostShare+todayRes.ByModel[1].CostShare)-1.0) > 1e-6 {
		t.Fatalf("ByModel CostShare sum = %.6f, want 1.0", todayRes.ByModel[0].CostShare+todayRes.ByModel[1].CostShare)
	}
	// RecentSessions: sess_1 shows LATEST harness/model/brand (OMP / claude-sonnet-4-5 / anthropic) & mixed cost source.
	if len(todayRes.RecentSessions) != 1 ||
		todayRes.RecentSessions[0].Harness != protocol.HarnessOMP ||
		todayRes.RecentSessions[0].Model != "anthropic/claude-sonnet-4-5" ||
		todayRes.RecentSessions[0].Brand != protocol.BrandAnthropic ||
		todayRes.RecentSessions[0].CostSource != protocol.UsageCostSourceMixed ||
		todayRes.RecentSessions[0].Turns != 2 {
		t.Fatalf("today RecentSessions mismatch: %+v", todayRes.RecentSessions)
	}

	// 2. 7D in UTC+8 (+480): includes A, B, C, D (4 turns); excludes E & F. Daily has 7 contiguous days.
	d7Res, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRange7D,
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(7d): %v", err)
	}
	if d7Res.Totals.Turns != 4 || len(d7Res.Daily) != 7 {
		t.Fatalf("7d turns=%d dailyLen=%d, want 4 and 7", d7Res.Totals.Turns, len(d7Res.Daily))
	}
	if d7Res.Daily[0].Date != "2026-12-06" || d7Res.Daily[6].Date != "2026-12-12" {
		t.Fatalf("7d Daily date bounds = [%s .. %s], want [2026-12-06 .. 2026-12-12]", d7Res.Daily[0].Date, d7Res.Daily[6].Date)
	}
	if d7Res.Daily[0].Turns != 1 || d7Res.Daily[1].Turns != 0 || d7Res.Daily[5].Turns != 1 || d7Res.Daily[6].Turns != 2 {
		t.Fatalf("7d Daily bucket counts unexpected: %+v", d7Res.Daily)
	}

	// 3. 30D (also test default empty range -> 30d): includes A..E (5 turns); 30 contiguous daily buckets.
	d30Res, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(default 30d): %v", err)
	}
	if d30Res.Range != protocol.UsageRange30D || d30Res.Totals.Turns != 5 || len(d30Res.Daily) != 30 {
		t.Fatalf("30d range=%q turns=%d dailyLen=%d, want 30d/5/30", d30Res.Range, d30Res.Totals.Turns, len(d30Res.Daily))
	}

	// 4. ALL (span 2026-10-01..2026-12-12 = 73 days <= 90 -> dense contiguous zero-filled).
	allRes, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRangeAll,
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(all): %v", err)
	}
	if allRes.From != nil {
		t.Fatalf("all From = %v, want nil", allRes.From)
	}
	if allRes.Totals.Turns != 6 || allRes.Totals.UnpricedTurns != 1 {
		t.Fatalf("all turns=%d unpriced=%d, want 6/1", allRes.Totals.Turns, allRes.Totals.UnpricedTurns)
	}
	if len(allRes.Daily) != 73 || allRes.Daily[0].Date != "2026-10-01" || allRes.Daily[72].Date != "2026-12-12" {
		t.Fatalf("all dense daily len=%d bounds=[%s..%s], want 73 [2026-10-01..2026-12-12]",
			len(allRes.Daily), allRes.Daily[0].Date, allRes.Daily[len(allRes.Daily)-1].Date)
	}

	// 5. Harness filter & ProjectID filter
	codexOnly, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRangeAll,
		Harness:               protocol.HarnessCodex,
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(codex filter): %v", err)
	}
	if codexOnly.Totals.Turns != 2 || len(codexOnly.ByHarness) != 1 || codexOnly.ByHarness[0].Harness != protocol.HarnessCodex || codexOnly.ByHarness[0].Brand != protocol.BrandCodex {
		t.Fatalf("codex filter mismatch: totals=%+v byHarness=%+v", codexOnly.Totals, codexOnly.ByHarness)
	}

	betaOnly, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRangeAll,
		ProjectID:             "proj_beta",
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(project filter): %v", err)
	}
	if betaOnly.Totals.Turns != 2 || len(betaOnly.ByProject) != 1 || betaOnly.ByProject[0].ProjectID != "proj_beta" {
		t.Fatalf("project filter mismatch: totals=%+v byProject=%+v", betaOnly.Totals, betaOnly.ByProject)
	}

	// 6. ALL with span > 90 days -> sparse sorted non-empty days only.
	if err := st.RecordUsage(ctx, store.UsageRecord{
		EventSeq:     8,
		SessionID:    "sess_ancient",
		ProjectID:    "proj_legacy",
		ProjectName:  "legacy",
		SessionTitle: "Ancient",
		Harness:      protocol.HarnessCodex,
		Model:        "gpt-5.3-codex",
		InputTokens:  500,
		OutputTokens: 100,
		CreatedAt:    time.Date(2026, 6, 1, 4, 0, 0, 0, time.UTC), // >180 days ago
	}); err != nil {
		t.Fatalf("RecordUsage ancient: %v", err)
	}
	sparseAll, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRangeAll,
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(all sparse): %v", err)
	}
	// Distinct recorded local dates: 2026-06-01, 2026-10-01, 2026-12-05, 2026-12-06, 2026-12-11, 2026-12-12 => 6 sparse days
	if len(sparseAll.Daily) != 6 || sparseAll.Daily[0].Date != "2026-06-01" || sparseAll.Daily[5].Date != "2026-12-12" {
		t.Fatalf("sparse all daily = %+v, want 6 sorted recorded days [2026-06-01..2026-12-12]", sparseAll.Daily)
	}

	// 7. RecentSessions cap at 20 sorted by LastUsedAt DESC.
	for i := 0; i < 25; i++ {
		if err := st.RecordUsage(ctx, store.UsageRecord{
			SessionID:    fmt.Sprintf("sess_cap_%02d", i),
			ProjectID:    "proj_cap",
			ProjectName:  "cap",
			SessionTitle: fmt.Sprintf("Cap %02d", i),
			Harness:      protocol.HarnessCodex,
			Model:        "gpt-5.3-codex",
			InputTokens:  100,
			OutputTokens: 50,
			CreatedAt:    now.Add(-time.Duration(25-i) * time.Second),
		}); err != nil {
			t.Fatalf("RecordUsage cap %d: %v", i, err)
		}
	}
	capRes, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRangeToday,
		ProjectID:             "proj_cap",
		TimezoneOffsetMinutes: 480,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(cap): %v", err)
	}
	if len(capRes.RecentSessions) != 20 {
		t.Fatalf("RecentSessions len = %d, want 20", len(capRes.RecentSessions))
	}
	if capRes.RecentSessions[0].SessionID != "sess_cap_24" || capRes.RecentSessions[19].SessionID != "sess_cap_05" {
		t.Fatalf("RecentSessions order unexpected: first=%s last=%s", capRes.RecentSessions[0].SessionID, capRes.RecentSessions[19].SessionID)
	}
}

func TestUsageLedgerDurabilityAcrossSessionAndProjectDeletes(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "usage-durability.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

	projAlive := protocol.Project{
		ID:       "proj_alive",
		HostID:   "local",
		Name:     "Original Alive Name",
		RootPath: "/workspace/alive",
	}
	projDoomed := protocol.Project{
		ID:       "proj_doomed",
		HostID:   "local",
		Name:     "Doomed Repo Snapshot",
		RootPath: "/workspace/doomed",
	}
	if err := st.UpsertProject(ctx, projAlive); err != nil {
		t.Fatalf("UpsertProject alive: %v", err)
	}
	if err := st.UpsertProject(ctx, projDoomed); err != nil {
		t.Fatalf("UpsertProject doomed: %v", err)
	}

	sessKept := protocol.Session{
		ID:        "sess_kept",
		ProjectID: projAlive.ID,
		HostID:    "local",
		Title:     "Original Kept Title",
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5.3-codex",
	}
	sessDeleted := protocol.Session{
		ID:        "sess_deleted",
		ProjectID: projAlive.ID,
		HostID:    "local",
		Title:     "Deleted Session Snapshot",
		Harness:   protocol.HarnessOMP,
		Model:     "anthropic/claude-sonnet-4-5",
	}
	sessInDoomed := protocol.Session{
		ID:        "sess_in_doomed",
		ProjectID: projDoomed.ID,
		HostID:    "local",
		Title:     "Doomed Project Session Snapshot",
		Harness:   protocol.HarnessOpenCode,
		Model:     "gemini-2.5-pro",
	}
	for _, s := range []protocol.Session{sessKept, sessDeleted, sessInDoomed} {
		if err := st.CreateSession(ctx, s); err != nil {
			t.Fatalf("CreateSession(%s): %v", s.ID, err)
		}
	}

	for i, rec := range []store.UsageRecord{
		{
			EventSeq:     10,
			SessionID:    sessKept.ID,
			ProjectID:    projAlive.ID,
			ProjectName:  projAlive.Name,
			SessionTitle: sessKept.Title,
			Harness:      sessKept.Harness,
			Model:        sessKept.Model,
			InputTokens:  1000,
			OutputTokens: 200,
			CreatedAt:    now.Add(-3 * time.Minute),
		},
		{
			EventSeq:     11,
			SessionID:    sessDeleted.ID,
			ProjectID:    projAlive.ID,
			ProjectName:  projAlive.Name,
			SessionTitle: sessDeleted.Title,
			Harness:      sessDeleted.Harness,
			Model:        sessDeleted.Model,
			InputTokens:  2000,
			OutputTokens: 400,
			CreatedAt:    now.Add(-2 * time.Minute),
		},
		{
			EventSeq:     12,
			SessionID:    sessInDoomed.ID,
			ProjectID:    projDoomed.ID,
			ProjectName:  projDoomed.Name,
			SessionTitle: sessInDoomed.Title,
			Harness:      sessInDoomed.Harness,
			Model:        sessInDoomed.Model,
			InputTokens:  3000,
			OutputTokens: 600,
			CreatedAt:    now.Add(-1 * time.Minute),
		},
	} {
		if err := st.RecordUsage(ctx, rec); err != nil {
			t.Fatalf("RecordUsage[%d]: %v", i, err)
		}
	}

	// Rename active project and session -> summary must prefer current live names.
	projAlive.Name = "Renamed Alive Repo"
	if err := st.UpsertProject(ctx, projAlive); err != nil {
		t.Fatalf("UpsertProject rename: %v", err)
	}
	sessKept.Title = "Renamed Kept Title"
	if err := st.UpdateSession(ctx, sessKept); err != nil {
		t.Fatalf("UpdateSession rename: %v", err)
	}

	// Delete one session and one entire project -> usage_records MUST survive!
	if err := st.DeleteSession(ctx, sessDeleted.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if err := st.DeleteProject(ctx, projDoomed.ID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}

	res, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range: protocol.UsageRangeAll,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary after deletes: %v", err)
	}

	if res.Totals.Turns != 3 || res.Totals.Sessions != 3 {
		t.Fatalf("expected all 3 turns/sessions preserved after deletes, got turns=%d sessions=%d", res.Totals.Turns, res.Totals.Sessions)
	}

	byProj := map[string]protocol.UsageProjectBreakdown{}
	for _, p := range res.ByProject {
		byProj[p.ProjectID] = p
	}
	if byProj["proj_alive"].ProjectName != "Renamed Alive Repo" {
		t.Fatalf("alive project name = %q, want Renamed Alive Repo", byProj["proj_alive"].ProjectName)
	}
	if byProj["proj_doomed"].ProjectName != "Doomed Repo Snapshot" {
		t.Fatalf("deleted project snapshotted name = %q, want Doomed Repo Snapshot", byProj["proj_doomed"].ProjectName)
	}

	bySess := map[string]protocol.UsageRecentSession{}
	for _, s := range res.RecentSessions {
		bySess[s.SessionID] = s
	}
	if bySess["sess_kept"].Title != "Renamed Kept Title" || bySess["sess_kept"].ProjectName != "Renamed Alive Repo" {
		t.Fatalf("kept session mismatch: %+v", bySess["sess_kept"])
	}
	if bySess["sess_deleted"].Title != "Deleted Session Snapshot" || bySess["sess_deleted"].ProjectName != "Renamed Alive Repo" {
		t.Fatalf("deleted session mismatch: %+v", bySess["sess_deleted"])
	}
	if bySess["sess_in_doomed"].Title != "Doomed Project Session Snapshot" || bySess["sess_in_doomed"].ProjectName != "Doomed Repo Snapshot" {
		t.Fatalf("doomed project session mismatch: %+v", bySess["sess_in_doomed"])
	}
}

func TestUsageBackfillFromHistoricalTurnCompletedEvents(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "usage-backfill.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("initial Open: %v", err)
	}

	proj := protocol.Project{
		ID:       "proj_bf",
		HostID:   "local",
		Name:     "Backfill Repo",
		RootPath: "/workspace/backfill",
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertProject: %v", err)
	}

	sessCodex := protocol.Session{
		ID:        "sess_bf_codex",
		ProjectID: proj.ID,
		HostID:    "local",
		Title:     "Legacy Codex Thread",
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5.3-codex",
	}
	sessOMP := protocol.Session{
		ID:        "sess_bf_omp",
		ProjectID: proj.ID,
		HostID:    "local",
		Title:     "Legacy OMP Thread",
		Harness:   protocol.HarnessOMP,
		Model:     "anthropic/claude-sonnet-4-5",
	}
	if err := st.CreateSession(ctx, sessCodex); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession codex: %v", err)
	}
	if err := st.CreateSession(ctx, sessOMP); err != nil {
		_ = st.Close()
		t.Fatalf("CreateSession omp: %v", err)
	}

	// Non-usage event (ignored by backfill).
	if _, err := st.AppendEvent(ctx, sessCodex.ID, "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t1",
		Prompt: "Hello",
	}); err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent turn.started: %v", err)
	}

	// 1. Legacy turn.completed without payload.Harness/Model -> inherits session harness & model; estimates cost.
	ev1, err := st.AppendEvent(ctx, sessCodex.ID, "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t1",
		StopReason: "end_turn",
		DurationMs: 1200,
		Usage: &protocol.TokenUsage{
			InputTokens:  2100,
			OutputTokens: 450,
			CachedTokens: 900,
		},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent ev1: %v", err)
	}

	// 2. turn.completed with payload-level Model override and harness-reported CostUSD.
	ev2, err := st.AppendEvent(ctx, sessOMP.ID, "t2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t2",
		StopReason: "end_turn",
		DurationMs: 2500,
		Harness:    protocol.HarnessOMP,
		Model:      "claude-opus-4-6",
		Usage: &protocol.TokenUsage{
			InputTokens:  1000,
			OutputTokens: 600,
			CostUSD:      0.088,
		},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent ev2: %v", err)
	}

	// 3. Cancelled turn with Usage == nil -> MUST be skipped by backfill.
	if _, err := st.AppendEvent(ctx, sessCodex.ID, "t3", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t3",
		StopReason: "cancelled",
	}); err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent ev3 cancelled nil usage: %v", err)
	}

	// 4. Cancelled turn WITH Usage != nil -> MUST be backfilled (tokens were consumed).
	if _, err := st.AppendEvent(ctx, sessCodex.ID, "t4", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t4",
		StopReason: "cancelled",
		Usage: &protocol.TokenUsage{
			InputTokens:  500,
			OutputTokens: 100,
		},
	}); err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent ev4 cancelled with usage: %v", err)
	}

	// 5. Completed turn with Usage == nil and StopReason == "end_turn" -> backfilled as 1 turn with unknown cost.
	if _, err := st.AppendEvent(ctx, sessOMP.ID, "t5", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "t5",
		StopReason: "end_turn",
	}); err != nil {
		_ = st.Close()
		t.Fatalf("AppendEvent ev5 end_turn nil usage: %v", err)
	}

	// Pre-record ev1 manually to verify backfill does not duplicate already-recorded event_seq entries.
	if err := st.RecordUsage(ctx, store.UsageRecord{
		EventSeq:     ev1.Seq,
		SessionID:    sessCodex.ID,
		TurnID:       "t1",
		ProjectID:    proj.ID,
		ProjectName:  proj.Name,
		SessionTitle: sessCodex.Title,
		Harness:      sessCodex.Harness,
		Model:        sessCodex.Model,
		StopReason:   "end_turn",
		InputTokens:  2100,
		OutputTokens: 450,
		CachedTokens: 900,
		CreatedAt:    ev1.Timestamp,
	}); err != nil {
		_ = st.Close()
		t.Fatalf("pre-RecordUsage ev1: %v", err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close initial store: %v", err)
	}

	// Re-open #1 triggers automatic backfillUsageFromEvents on startup.
	reopened1, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen #1: %v", err)
	}
	now := time.Now().UTC().Add(time.Second)
	res1, err := reopened1.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range: protocol.UsageRangeAll,
	}, now)
	if err != nil {
		_ = reopened1.Close()
		t.Fatalf("QueryUsageSummary after reopen #1: %v", err)
	}
	if err := reopened1.Close(); err != nil {
		t.Fatalf("Close reopened #1: %v", err)
	}

	// Expect 4 turns: ev1 (pre-recorded), ev2 (reported), ev4 (cancelled w/ usage), ev5 (end_turn nil usage).
	// ev3 (cancelled nil usage) MUST be skipped.
	if res1.Totals.Turns != 4 {
		t.Fatalf("reopen #1 Totals.Turns = %d, want 4 (res=%+v)", res1.Totals.Turns, res1)
	}
	if res1.Totals.Sessions != 2 {
		t.Fatalf("reopen #1 Totals.Sessions = %d, want 2", res1.Totals.Sessions)
	}
	// Total tokens: ev1(2550) + ev2(1600) + ev4(600) + ev5(0) = 4750
	if res1.Totals.TotalTokens != 4750 {
		t.Fatalf("reopen #1 Totals.TotalTokens = %d, want 4750", res1.Totals.TotalTokens)
	}
	if math.Abs(res1.Totals.ReportedCostUSD-0.088) > 1e-6 {
		t.Fatalf("reopen #1 ReportedCostUSD = %.6f, want 0.088", res1.Totals.ReportedCostUSD)
	}
	if res1.Totals.UnpricedTurns != 1 {
		t.Fatalf("reopen #1 UnpricedTurns = %d, want 1", res1.Totals.UnpricedTurns)
	}

	// Confirm ev2 row carried exact event_seq and created_at_ms in SQLite.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	var (
		rowCount      int
		ev2Model      string
		ev2CostSource string
		ev2CreatedMs  int64
	)
	if err := rawDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM usage_records").Scan(&rowCount); err != nil {
		_ = rawDB.Close()
		t.Fatalf("count usage_records: %v", err)
	}
	if rowCount != 4 {
		_ = rawDB.Close()
		t.Fatalf("usage_records count after reopen #1 = %d, want 4", rowCount)
	}
	if err := rawDB.QueryRowContext(ctx, "SELECT model, cost_source, created_at_ms FROM usage_records WHERE event_seq = ?", ev2.Seq).
		Scan(&ev2Model, &ev2CostSource, &ev2CreatedMs); err != nil {
		_ = rawDB.Close()
		t.Fatalf("query backfilled ev2: %v", err)
	}
	if ev2Model != "claude-opus-4-6" || ev2CostSource != protocol.UsageCostSourceReported || ev2CreatedMs != ev2.Timestamp.UnixMilli() {
		_ = rawDB.Close()
		t.Fatalf("backfilled ev2 mismatch: model=%q src=%q ts=%d (want claude-opus-4-6/reported/%d)",
			ev2Model, ev2CostSource, ev2CreatedMs, ev2.Timestamp.UnixMilli())
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	// Re-open #2 MUST be 100% idempotent with zero duplicated rows.
	reopened2, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen #2: %v", err)
	}
	defer func() { _ = reopened2.Close() }()

	res2, err := reopened2.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range: protocol.UsageRangeAll,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary after reopen #2: %v", err)
	}
	if res2.Totals.Turns != 4 || res2.Totals.TotalTokens != 4750 || math.Abs(res2.Totals.CostUSD-res1.Totals.CostUSD) > 1e-6 {
		t.Fatalf("reopen #2 changed totals! got %+v, want %+v", res2.Totals, res1.Totals)
	}
}

func TestUsageSummarySupportsDroidHarnessFilterAndBrand(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	if err := st.RecordUsage(ctx, store.UsageRecord{
		EventSeq:         501,
		SessionID:        "sess-droid-1",
		TurnID:           "turn-droid-1",
		ProjectID:        "proj-skein",
		ProjectName:      "skein",
		SessionTitle:     "Droid ACP Task",
		Harness:          protocol.HarnessDroid,
		Model:            "anthropic/claude-sonnet-4-5",
		InputTokens:      4000,
		OutputTokens:     1000,
		CachedTokens:     2000,
		CacheWriteTokens: 500,
		CostUSD:          0.032,
		CostSource:       protocol.UsageCostSourceReported,
		CreatedAt:        now.Add(-10 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordUsage droid: %v", err)
	}

	res, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{
		Range:   protocol.UsageRangeToday,
		Harness: protocol.HarnessDroid,
	}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary(droid): %v", err)
	}
	if res.Totals.Turns != 1 || res.Totals.TotalTokens != 7500 {
		t.Fatalf("unexpected Droid totals: %+v", res.Totals)
	}
	if len(res.ByHarness) != 1 || res.ByHarness[0].Harness != protocol.HarnessDroid || res.ByHarness[0].Brand != protocol.BrandDroid {
		t.Fatalf("unexpected Droid ByHarness: %+v", res.ByHarness)
	}
	if len(res.ByModel) != 1 || res.ByModel[0].Harness != protocol.HarnessDroid || res.ByModel[0].Brand != protocol.BrandAnthropic {
		t.Fatalf("unexpected Droid ByModel: %+v", res.ByModel)
	}
}

func TestUsageDynamicRepricingWithOnlineResolver(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:): %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)

	// 1. Record a brand-new model BEFORE any online pricing resolver is attached -> stored as unknown/unpriced.
	if err := st.RecordUsage(ctx, store.UsageRecord{
		EventSeq:     701,
		SessionID:    "sess-new-model",
		TurnID:       "t-1",
		ProjectID:    "proj-1",
		ProjectName:  "skein",
		SessionTitle: "New Model Thread",
		Harness:      protocol.HarnessAntigravity,
		Model:        "acme/ultra-coder-9-xhigh",
		InputTokens:  100_000,
		OutputTokens: 20_000,
		CachedTokens: 50_000,
		CreatedAt:    now.Add(-5 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordUsage new model: %v", err)
	}

	// 2. Record a harness-reported turn for the SAME model -> must ALWAYS stay reported and untouched.
	if err := st.RecordUsage(ctx, store.UsageRecord{
		EventSeq:     702,
		SessionID:    "sess-reported",
		TurnID:       "t-2",
		ProjectID:    "proj-1",
		ProjectName:  "skein",
		SessionTitle: "Reported Thread",
		Harness:      protocol.HarnessOMP,
		Model:        "acme/ultra-coder-9",
		InputTokens:  100_000,
		OutputTokens: 20_000,
		CostUSD:      0.99,
		CostSource:   protocol.UsageCostSourceReported,
		CreatedAt:    now.Add(-4 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordUsage reported: %v", err)
	}

	before, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{Range: protocol.UsageRangeToday}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary before resolver: %v", err)
	}
	if before.Totals.UnpricedTurns != 1 || math.Abs(before.Totals.EstimatedCostUSD) > 1e-6 || math.Abs(before.Totals.ReportedCostUSD-0.99) > 1e-6 {
		t.Fatalf("before resolver unexpected totals: %+v", before.Totals)
	}

	// Attach online pricing snapshot for acme/ultra-coder-9 ($2 in, $10 out, $0.2 cache_read).
	snap := protocol.BuildPricingSnapshot(now, []string{"openrouter"}, []protocol.PricingCatalogEntry{{
		Provider: "openrouter",
		ModelID:  "acme/ultra-coder-9",
		Pricing: protocol.ModelPricing{
			InputPerMTok:      2.0,
			OutputPerMTok:     10.0,
			CacheReadPerMTok:  0.20,
			CacheWritePerMTok: 2.0,
		},
		Priority: 300,
	}})
	st.SetPricingResolver(&snap)

	after, err := st.QueryUsageSummary(ctx, protocol.UsageSummaryParams{Range: protocol.UsageRangeToday}, now)
	if err != nil {
		t.Fatalf("QueryUsageSummary after resolver: %v", err)
	}
	// Historical unpriced turn is automatically priced: 100K*$2/M ($0.20) + 50K*$0.20/M ($0.01) + 20K*$10/M ($0.20) = $0.41.
	if after.Totals.UnpricedTurns != 0 {
		t.Fatalf("expected UnpricedTurns=0 after online resolver, got %d", after.Totals.UnpricedTurns)
	}
	if math.Abs(after.Totals.EstimatedCostUSD-0.41) > 1e-6 {
		t.Fatalf("EstimatedCostUSD = %.6f, want 0.41", after.Totals.EstimatedCostUSD)
	}
	if math.Abs(after.Totals.ReportedCostUSD-0.99) > 1e-6 {
		t.Fatalf("ReportedCostUSD = %.6f, want 0.99 (reported cost must never be overwritten)", after.Totals.ReportedCostUSD)
	}
	if math.Abs(after.Totals.CostUSD-1.40) > 1e-6 {
		t.Fatalf("CostUSD = %.6f, want 1.40", after.Totals.CostUSD)
	}
	var foundModel bool
	for _, m := range after.ByModel {
		if m.Model == "acme/ultra-coder-9-xhigh" {
			foundModel = true
			if m.InputPricePerMTok != 2.0 || m.OutputPricePerMTok != 10.0 || m.PricingSource != protocol.UsagePricingSourceOnline {
				t.Fatalf("unexpected ByModel unit pricing: %+v", m)
			}
			if m.CostSource != protocol.UsageCostSourceEstimated || math.Abs(m.CostUSD-0.41) > 1e-6 {
				t.Fatalf("unexpected ByModel recomputed cost: %+v", m)
			}
		}
	}
	if !foundModel {
		t.Fatalf("missing acme/ultra-coder-9-xhigh in ByModel: %+v", after.ByModel)
	}
}
