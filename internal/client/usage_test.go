package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type mockUsageHost struct {
	mu         sync.Mutex
	hostID     string
	token      string
	lastParams protocol.UsageSummaryParams
	calls      int
	handler    func(params protocol.UsageSummaryParams) (any, *protocol.RPCError)
}

func startMockUsageWSServer(t *testing.T, m *mockUsageHost) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("/ws", transport.NewWSServerHandler(
		protocol.TransportLocal,
		transport.StaticBearerAuth(m.token),
		func(ctx context.Context, stream transport.Stream) {
			for {
				raw, err := stream.ReadFrame(ctx)
				if err != nil {
					return
				}
				var req protocol.Request
				if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
					continue
				}
				var resp *protocol.Response
				switch req.Method {
				case protocol.MethodAuthHandshake:
					resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
						HostID:        m.hostID,
						HostName:      m.hostID,
						DaemonVersion: "0.2.0",
						SchemaVersion: protocol.SchemaVersion,
						CurrentSeq:    0,
						ZeroTelemetry: true,
					})
				case protocol.MethodEventsSubscribe:
					resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
				case protocol.MethodUsageSummary:
					var p protocol.UsageSummaryParams
					_ = json.Unmarshal(req.Params, &p)
					m.mu.Lock()
					m.lastParams = p
					m.calls++
					fn := m.handler
					m.mu.Unlock()
					if fn == nil {
						resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "no handler", nil))
					} else {
						res, rpcErr := fn(p)
						if rpcErr != nil {
							resp = protocol.NewErrorResponse(*req.ID, rpcErr)
						} else {
							resp, _ = protocol.NewResponse(*req.ID, res)
						}
					}
				default:
					resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
				}
				out, _ := json.Marshal(resp)
				if wErr := stream.WriteFrame(ctx, out); wErr != nil {
					return
				}
			}
		},
	))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
}

func connectMockUsageHost(t *testing.T, pool *client.Pool, m *mockUsageHost) {
	t.Helper()
	wsURL := startMockUsageWSServer(t, m)
	if err := pool.AddHost(protocol.HostInfo{
		ID:      m.hostID,
		Name:    m.hostID,
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, m.token); err != nil {
		t.Fatalf("AddHost(%s): %v", m.hostID, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.ConnectHost(ctx, m.hostID); err != nil {
		t.Fatalf("ConnectHost(%s): %v", m.hostID, err)
	}
}

func TestPoolGetUsageSummary(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	from := now.Add(-7 * 24 * time.Hour)

	wrappedMode := false
	hostA := &mockUsageHost{
		hostID: "host-a",
		token:  "tok-a",
		handler: func(p protocol.UsageSummaryParams) (any, *protocol.RPCError) {
			res := protocol.UsageSummaryResult{
				HostID: "daemon-self-id", // Pool must overwrite with canonical pool hostID
				Range:  p.Range,
				From:   &from,
				To:     now,
				Totals: protocol.UsageTotals{
					Turns:        4,
					Sessions:     2,
					InputTokens:  4000,
					OutputTokens: 1000,
					CachedTokens: 2000,
					TotalTokens:  7000,
					CostUSD:      0.15,
					CacheHitRate: 0.3333,
				},
				ByModel: []protocol.UsageModelBreakdown{{
					Model:       "gpt-5.3-codex",
					Harness:     protocol.HarnessCodex,
					Turns:       4,
					TotalTokens: 7000,
					CostUSD:     0.15,
					CostSource:  protocol.UsageCostSourceEstimated,
					LastUsedAt:  now,
				}},
				// Intentionally leave ByHarness, ByProject, Daily nil to test slice normalization.
				RecentSessions: []protocol.UsageRecentSession{
					{
						SessionID:   "sess-1",
						Title:       "Unstamped session",
						Harness:     protocol.HarnessCodex,
						Model:       "gpt-5.3-codex",
						Turns:       3,
						TotalTokens: 5000,
						CostUSD:     0.10,
						LastUsedAt:  now,
					},
					{
						SessionID:   "sess-2",
						HostID:      "custom-origin",
						Title:       "Already stamped session",
						Harness:     protocol.HarnessOMP,
						Model:       "claude-sonnet-4.5",
						Turns:       1,
						TotalTokens: 2000,
						CostUSD:     0.05,
						LastUsedAt:  now.Add(-time.Minute),
					},
				},
				GeneratedAt: now,
			}
			if wrappedMode {
				return map[string]any{"summary": res}, nil
			}
			return res, nil
		},
	}

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })
	connectMockUsageHost(t, pool, hostA)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Direct JSON response + empty range normalization ("30d").
	res, err := pool.GetUsageSummary(ctx, "host-a", protocol.UsageSummaryParams{
		TimezoneOffsetMinutes: 480,
	})
	if err != nil {
		t.Fatalf("GetUsageSummary(direct): %v", err)
	}
	if hostA.lastParams.Range != protocol.UsageRange30D {
		t.Fatalf("expected normalized range 30d sent to daemon, got %q", hostA.lastParams.Range)
	}
	if res.HostID != "host-a" {
		t.Fatalf("HostID = %q, want host-a", res.HostID)
	}
	if res.ByHarness == nil || res.ByProject == nil || res.Daily == nil {
		t.Fatalf("expected nil breakdown slices normalized to non-nil empty slices: %+v", res)
	}
	if len(res.ByModel) != 1 || res.ByModel[0].Brand != protocol.BrandOpenAI {
		t.Fatalf("expected empty model brand resolved to openai, got %+v", res.ByModel)
	}
	if len(res.RecentSessions) != 2 {
		t.Fatalf("expected 2 recent sessions, got %d", len(res.RecentSessions))
	}
	if res.RecentSessions[0].HostID != "host-a" {
		t.Fatalf("expected empty RecentSessions[0].HostID stamped with host-a, got %q", res.RecentSessions[0].HostID)
	}
	if res.RecentSessions[1].HostID != "custom-origin" {
		t.Fatalf("expected non-empty RecentSessions[1].HostID preserved, got %q", res.RecentSessions[1].HostID)
	}

	// 2. Wrapped `{"summary": ...}` response + mixed-case range normalization.
	wrappedMode = true
	resWrapped, err := pool.GetUsageSummary(ctx, "host-a", protocol.UsageSummaryParams{
		Range: protocol.UsageRange(" 7D "),
	})
	if err != nil {
		t.Fatalf("GetUsageSummary(wrapped): %v", err)
	}
	if hostA.lastParams.Range != protocol.UsageRange7D || resWrapped.Range != protocol.UsageRange7D {
		t.Fatalf("expected range 7d, sent=%q got=%q", hostA.lastParams.Range, resWrapped.Range)
	}
	if resWrapped.Totals.TotalTokens != 7000 {
		t.Fatalf("wrapped Totals.TotalTokens = %d, want 7000", resWrapped.Totals.TotalTokens)
	}

	// 3. Invalid range rejected locally without calling RPC.
	callsBefore := hostA.calls
	if _, err := pool.GetUsageSummary(ctx, "host-a", protocol.UsageSummaryParams{Range: "99d"}); err == nil {
		t.Fatal("expected error for invalid usage range")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams RPCError, got %v", err)
		}
	}
	if hostA.calls != callsBefore {
		t.Fatalf("invalid range should not trigger RPC call")
	}

	// 4. Unknown / disconnected host error.
	if _, err := pool.GetUsageSummary(ctx, "host-missing", protocol.UsageSummaryParams{}); err == nil {
		t.Fatal("expected error for unknown host")
	}
}

func TestPoolGetAllHostsUsageSummary(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. 0 connected hosts (including registered-but-disconnected host) returns empty initialized result.
	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })
	_ = pool.AddHost(protocol.HostInfo{
		ID:      "host-offline",
		Name:    "offline",
		Mode:    protocol.TransportLocal,
		Address: "ws://127.0.0.1:1/ws",
	}, "tok-off")

	emptyRes, err := pool.GetAllHostsUsageSummary(ctx, protocol.UsageSummaryParams{})
	if err != nil {
		t.Fatalf("GetAllHostsUsageSummary(0 hosts): %v", err)
	}
	if emptyRes.Range != protocol.UsageRange30D || emptyRes.To.IsZero() || emptyRes.HostID != "" {
		t.Fatalf("unexpected 0-host summary metadata: %+v", emptyRes)
	}
	if emptyRes.ByModel == nil || emptyRes.ByHarness == nil || emptyRes.ByProject == nil ||
		emptyRes.Daily == nil || emptyRes.RecentSessions == nil {
		t.Fatalf("expected all slices initialized non-nil on 0-host summary: %+v", emptyRes)
	}

	// 2. 1 connected host delegates directly to GetUsageSummary.
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	from1 := now.Add(-24 * time.Hour)
	host1 := &mockUsageHost{
		hostID: "host-1",
		token:  "tok-1",
		handler: func(p protocol.UsageSummaryParams) (any, *protocol.RPCError) {
			return protocol.UsageSummaryResult{
				Range: p.Range,
				From:  &from1,
				To:    now,
				Totals: protocol.UsageTotals{
					Turns:           5,
					Sessions:        2,
					InputTokens:     1000,
					OutputTokens:    500,
					CachedTokens:    1000,
					TotalTokens:     2500,
					CostUSD:         0.20,
					ReportedCostUSD: 0.20,
					CacheHitRate:    0.5,
				},
				ByModel: []protocol.UsageModelBreakdown{{
					Model:       "claude-sonnet-4.5",
					Harness:     protocol.HarnessOMP,
					Turns:       5,
					Sessions:    2,
					TotalTokens: 2500,
					CostUSD:     0.20,
					CostSource:  protocol.UsageCostSourceReported,
					LastUsedAt:  now,
				}},
				ByHarness: []protocol.UsageHarnessBreakdown{{
					Harness:     protocol.HarnessOMP,
					Turns:       5,
					Sessions:    2,
					TotalTokens: 2500,
					CostUSD:     0.20,
				}},
				ByProject: []protocol.UsageProjectBreakdown{{
					ProjectID:   "proj-1",
					ProjectName: "skein",
					Turns:       5,
					Sessions:    2,
					TotalTokens: 2500,
					CostUSD:     0.20,
				}},
				Daily: []protocol.UsageDailyPoint{{
					Date:        "2026-12-12",
					Turns:       5,
					InputTokens: 1000,
					TotalTokens: 2500,
					CostUSD:     0.20,
				}},
				RecentSessions: []protocol.UsageRecentSession{{
					SessionID:   "sess-h1",
					Title:       "Host 1 session",
					Harness:     protocol.HarnessOMP,
					Model:       "claude-sonnet-4.5",
					Turns:       5,
					TotalTokens: 2500,
					CostUSD:     0.20,
					LastUsedAt:  now.Add(-2 * time.Minute),
				}},
				GeneratedAt: now,
			}, nil
		},
	}
	connectMockUsageHost(t, pool, host1)

	oneRes, err := pool.GetAllHostsUsageSummary(ctx, protocol.UsageSummaryParams{Range: protocol.UsageRange7D})
	if err != nil {
		t.Fatalf("GetAllHostsUsageSummary(1 host): %v", err)
	}
	if oneRes.HostID != "host-1" || oneRes.Totals.Turns != 5 {
		t.Fatalf("expected direct delegation to host-1, got %+v", oneRes)
	}

	// 3. 2 connected hosts concurrently fetched and merged.
	from2 := now.Add(-48 * time.Hour)
	var failHost2 bool
	host2 := &mockUsageHost{
		hostID: "host-2",
		token:  "tok-2",
		handler: func(p protocol.UsageSummaryParams) (any, *protocol.RPCError) {
			if failHost2 {
				return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "host-2 failed", nil)
			}
			return protocol.UsageSummaryResult{
				Range: p.Range,
				From:  &from2,
				To:    now,
				Totals: protocol.UsageTotals{
					Turns:            3,
					Sessions:         1,
					InputTokens:      2000,
					OutputTokens:     500,
					CachedTokens:     500,
					TotalTokens:      2500,
					CostUSD:          0.30,
					EstimatedCostUSD: 0.30,
					CacheHitRate:     0.25,
				},
				ByModel: []protocol.UsageModelBreakdown{{
					Model:       "claude-sonnet-4.5",
					Harness:     protocol.HarnessOMP,
					Turns:       3,
					Sessions:    1,
					TotalTokens: 2500,
					CostUSD:     0.30,
					CostSource:  protocol.UsageCostSourceEstimated,
					LastUsedAt:  now.Add(5 * time.Minute),
				}},
				ByHarness: []protocol.UsageHarnessBreakdown{{
					Harness:     protocol.HarnessOMP,
					Turns:       3,
					Sessions:    1,
					TotalTokens: 2500,
					CostUSD:     0.30,
				}},
				ByProject: []protocol.UsageProjectBreakdown{{
					ProjectID:   "proj-1",
					ProjectName: "skein",
					Turns:       3,
					Sessions:    1,
					TotalTokens: 2500,
					CostUSD:     0.30,
				}},
				Daily: []protocol.UsageDailyPoint{
					{Date: "2026-12-11", Turns: 1, InputTokens: 500, TotalTokens: 500, CostUSD: 0.05},
					{Date: "2026-12-12", Turns: 2, InputTokens: 1500, TotalTokens: 2000, CostUSD: 0.25},
				},
				RecentSessions: []protocol.UsageRecentSession{{
					SessionID:   "sess-h2",
					Title:       "Host 2 session",
					Harness:     protocol.HarnessOMP,
					Model:       "claude-sonnet-4.5",
					Turns:       3,
					TotalTokens: 2500,
					CostUSD:     0.30,
					LastUsedAt:  now,
				}},
				GeneratedAt: now,
			}, nil
		},
	}
	connectMockUsageHost(t, pool, host2)

	merged, err := pool.GetAllHostsUsageSummary(ctx, protocol.UsageSummaryParams{Range: protocol.UsageRange7D})
	if err != nil {
		t.Fatalf("GetAllHostsUsageSummary(2 hosts): %v", err)
	}
	if merged.HostID != "" {
		t.Fatalf("expected empty HostID for multi-host merge, got %q", merged.HostID)
	}
	if merged.From == nil || !merged.From.Equal(from2) {
		t.Fatalf("expected earliest From=%v, got %v", from2, merged.From)
	}
	if merged.Totals.Turns != 8 || merged.Totals.Sessions != 3 || merged.Totals.TotalTokens != 5000 {
		t.Fatalf("unexpected merged totals: %+v", merged.Totals)
	}
	if math.Abs(merged.Totals.CostUSD-0.50) > 1e-9 {
		t.Fatalf("merged CostUSD = %.6f, want 0.50", merged.Totals.CostUSD)
	}
	// Host1 cached=1000, rate=0.5 => denom=2000. Host2 cached=500, rate=0.25 => denom=2000.
	// Combined cached=1500 / denom=4000 => 0.375.
	if math.Abs(merged.Totals.CacheHitRate-0.375) > 1e-6 {
		t.Fatalf("merged CacheHitRate = %.6f, want 0.375", merged.Totals.CacheHitRate)
	}
	if len(merged.ByModel) != 1 || merged.ByModel[0].CostSource != protocol.UsageCostSourceMixed {
		t.Fatalf("expected merged mixed model breakdown, got %+v", merged.ByModel)
	}
	if len(merged.Daily) != 2 || merged.Daily[0].Date != "2026-12-11" || merged.Daily[1].Date != "2026-12-12" || merged.Daily[1].Turns != 7 {
		t.Fatalf("unexpected merged daily points: %+v", merged.Daily)
	}
	if len(merged.RecentSessions) != 2 || merged.RecentSessions[0].SessionID != "sess-h2" || merged.RecentSessions[0].HostID != "host-2" || merged.RecentSessions[1].HostID != "host-1" {
		t.Fatalf("unexpected merged recent sessions: %+v", merged.RecentSessions)
	}

	// 4. Partial failure still returns surviving host summary.
	failHost2 = true
	partial, err := pool.GetAllHostsUsageSummary(ctx, protocol.UsageSummaryParams{Range: protocol.UsageRange7D})
	if err != nil {
		t.Fatalf("expected partial success when 1 of 2 hosts fails, got err=%v", err)
	}
	if partial.HostID != "host-1" || partial.Totals.Turns != 5 {
		t.Fatalf("unexpected partial summary: %+v", partial)
	}

	// 5. All hosts fail returns first error.
	host1.mu.Lock()
	host1.handler = func(_ protocol.UsageSummaryParams) (any, *protocol.RPCError) {
		return nil, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "host-1 failed", nil)
	}
	host1.mu.Unlock()
	_, err = pool.GetAllHostsUsageSummary(ctx, protocol.UsageSummaryParams{Range: protocol.UsageRange7D})
	if err == nil || !strings.Contains(err.Error(), "host-1 failed") {
		t.Fatalf("expected first host error when all fail, got %v", err)
	}
}

func TestMergeUsageSummaries(t *testing.T) {
	now := time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)

	// 0 inputs returns initialized empty result.
	empty := client.MergeUsageSummaries("", 0, now)
	if empty.Range != protocol.UsageRange30D || empty.HostID != "" || !empty.To.Equal(now) || !empty.GeneratedAt.Equal(now) {
		t.Fatalf("unexpected empty merge metadata: %+v", empty)
	}
	if empty.ByModel == nil || empty.ByHarness == nil || empty.ByProject == nil || empty.Daily == nil || empty.RecentSessions == nil {
		t.Fatalf("expected non-nil empty slices")
	}

	fromA := now.Add(-30 * 24 * time.Hour)
	fromB := now.Add(-7 * 24 * time.Hour)

	// Build 25 recent sessions across two hosts to verify descending sort + cap at 20.
	var recentA []protocol.UsageRecentSession
	var recentB []protocol.UsageRecentSession
	for i := 0; i < 13; i++ {
		recentA = append(recentA, protocol.UsageRecentSession{
			SessionID:   fmt.Sprintf("a-%02d", i),
			Title:       fmt.Sprintf("A %d", i),
			Harness:     protocol.HarnessCodex,
			Model:       "gpt-5.3-codex",
			Turns:       1,
			TotalTokens: 100,
			CostUSD:     0.01,
			LastUsedAt:  now.Add(-time.Duration(i*2) * time.Minute),
		})
	}
	for i := 0; i < 12; i++ {
		recentB = append(recentB, protocol.UsageRecentSession{
			SessionID:   fmt.Sprintf("b-%02d", i),
			Title:       fmt.Sprintf("B %d", i),
			Harness:     protocol.HarnessOMP,
			Model:       "claude-sonnet-4.5",
			Turns:       1,
			TotalTokens: 200,
			CostUSD:     0.02,
			LastUsedAt:  now.Add(-time.Duration(i*2+1) * time.Minute),
		})
	}

	resA := protocol.UsageSummaryResult{
		HostID: "host-a",
		Range:  protocol.UsageRange30D,
		From:   &fromA,
		To:     now.Add(-time.Hour),
		Totals: protocol.UsageTotals{
			Turns:            10,
			Sessions:         4,
			InputTokens:      10000, // Codex: includes cached 4000 => denom 10000
			OutputTokens:     2000,
			ReasoningTokens:  500,
			CachedTokens:     4000,
			CacheWriteTokens: 0,
			TotalTokens:      12000,
			CostUSD:          1.00,
			ReportedCostUSD:  0.60,
			EstimatedCostUSD: 0.40,
			UnpricedTurns:    1,
			CacheHitRate:     0.40,
		},
		ByModel: []protocol.UsageModelBreakdown{
			{
				Model:        "gpt-5.3-codex",
				DisplayName:  "GPT-5.3 Codex",
				Provider:     "openai",
				Harness:      protocol.HarnessCodex,
				Turns:        6,
				Sessions:     2,
				InputTokens:  6000,
				OutputTokens: 1000,
				CachedTokens: 3000,
				TotalTokens:  7000,
				CostUSD:      0.60,
				CostSource:   protocol.UsageCostSourceReported,
				LastUsedAt:   now.Add(-2 * time.Hour),
			},
			{
				Model:       "claude-sonnet-4.5",
				Harness:     protocol.HarnessOMP,
				Turns:       4,
				Sessions:    2,
				TotalTokens: 5000,
				CostUSD:     0.40,
				CostSource:  protocol.UsageCostSourceUnknown,
				LastUsedAt:  now.Add(-1 * time.Hour),
			},
		},
		ByHarness: []protocol.UsageHarnessBreakdown{
			{Harness: protocol.HarnessCodex, Turns: 6, Sessions: 2, TotalTokens: 7000, CostUSD: 0.60},
			{Harness: protocol.HarnessOMP, Turns: 4, Sessions: 2, TotalTokens: 5000, CostUSD: 0.40},
		},
		ByProject: []protocol.UsageProjectBreakdown{
			{ProjectID: "proj-1", ProjectName: "skein", Turns: 6, Sessions: 2, TotalTokens: 7000, CostUSD: 0.60},
			{ProjectID: "", ProjectName: "scratch", Turns: 4, Sessions: 2, TotalTokens: 5000, CostUSD: 0.40},
		},
		Daily: []protocol.UsageDailyPoint{
			{Date: "2026-12-10", Turns: 4, InputTokens: 3000, OutputTokens: 800, CachedTokens: 1000, TotalTokens: 4000, CostUSD: 0.30},
			{Date: "2026-12-12", Turns: 6, InputTokens: 7000, OutputTokens: 1200, CachedTokens: 3000, TotalTokens: 8000, CostUSD: 0.70},
		},
		RecentSessions: recentA,
	}

	resB := protocol.UsageSummaryResult{
		HostID: "host-b",
		Range:  protocol.UsageRange30D,
		From:   &fromB,
		To:     now,
		Totals: protocol.UsageTotals{
			Turns:            5,
			Sessions:         3,
			InputTokens:      4000, // OMP: excludes cached 6000 => denom 10000
			OutputTokens:     1000,
			ReasoningTokens:  200,
			CachedTokens:     6000,
			CacheWriteTokens: 0,
			TotalTokens:      8000,
			CostUSD:          1.00,
			ReportedCostUSD:  0.0,
			EstimatedCostUSD: 1.00,
			UnpricedTurns:    2,
			CacheHitRate:     0.60,
		},
		ByModel: []protocol.UsageModelBreakdown{
			{
				Model:        "gpt-5.3-codex",
				Harness:      protocol.HarnessCodex,
				Turns:        2,
				Sessions:     1,
				InputTokens:  2000,
				OutputTokens: 500,
				CachedTokens: 1000,
				TotalTokens:  3000,
				CostUSD:      0.40,
				CostSource:   protocol.UsageCostSourceEstimated,
				LastUsedAt:   now.Add(-10 * time.Minute),
			},
			{
				Model:       "claude-sonnet-4.5",
				Harness:     protocol.HarnessOMP,
				Turns:       2,
				Sessions:    1,
				TotalTokens: 4000,
				CostUSD:     0.60,
				CostSource:  protocol.UsageCostSourceEstimated,
				LastUsedAt:  now.Add(-30 * time.Minute),
			},
			{
				// Same model name as above, distinct harness -> must NOT merge with OMP slice!
				Model:       "claude-sonnet-4.5",
				Harness:     protocol.HarnessOpenCode,
				Turns:       1,
				Sessions:    1,
				TotalTokens: 1000,
				CostUSD:     0.0,
				CostSource:  protocol.UsageCostSourceUnknown,
				LastUsedAt:  now.Add(-5 * time.Minute),
			},
		},
		ByHarness: []protocol.UsageHarnessBreakdown{
			{Harness: protocol.HarnessCodex, Turns: 2, Sessions: 1, TotalTokens: 3000, CostUSD: 0.40},
			{Harness: protocol.HarnessOMP, Turns: 2, Sessions: 1, TotalTokens: 4000, CostUSD: 0.60},
			{Harness: protocol.HarnessOpenCode, Turns: 1, Sessions: 1, TotalTokens: 1000, CostUSD: 0.0},
		},
		ByProject: []protocol.UsageProjectBreakdown{
			{ProjectID: "proj-1", ProjectName: "skein", Turns: 3, Sessions: 2, TotalTokens: 5000, CostUSD: 0.70},
			{ProjectID: "", ProjectName: "scratch", Turns: 2, Sessions: 1, TotalTokens: 3000, CostUSD: 0.30},
		},
		Daily: []protocol.UsageDailyPoint{
			{Date: "2026-12-11", Turns: 2, InputTokens: 1500, OutputTokens: 400, CachedTokens: 2000, TotalTokens: 3000, CostUSD: 0.40},
			{Date: "2026-12-12", Turns: 3, InputTokens: 2500, OutputTokens: 600, CachedTokens: 4000, TotalTokens: 5000, CostUSD: 0.60},
		},
		RecentSessions: recentB,
	}

	got := client.MergeUsageSummaries(protocol.UsageRange30D, 0, now, resA, resB)

	if got.HostID != "" {
		t.Fatalf("HostID = %q, want empty", got.HostID)
	}
	if got.From == nil || !got.From.Equal(fromA) {
		t.Fatalf("From = %v, want earliest %v", got.From, fromA)
	}
	if !got.To.Equal(now) || !got.GeneratedAt.Equal(now) {
		t.Fatalf("To=%v GeneratedAt=%v, want %v", got.To, got.GeneratedAt, now)
	}

	// Totals check.
	if got.Totals.Turns != 15 || got.Totals.Sessions != 7 || got.Totals.TotalTokens != 20000 ||
		got.Totals.InputTokens != 14000 || got.Totals.OutputTokens != 3000 ||
		got.Totals.ReasoningTokens != 700 || got.Totals.CachedTokens != 10000 ||
		got.Totals.UnpricedTurns != 3 {
		t.Fatalf("unexpected Totals counts: %+v", got.Totals)
	}
	if math.Abs(got.Totals.CostUSD-2.00) > 1e-9 ||
		math.Abs(got.Totals.ReportedCostUSD-0.60) > 1e-9 ||
		math.Abs(got.Totals.EstimatedCostUSD-1.40) > 1e-9 {
		t.Fatalf("unexpected Totals costs: %+v", got.Totals)
	}
	// Weighted cache hit rate: (4000 + 6000) / (10000 + 10000) = 0.50.
	if math.Abs(got.Totals.CacheHitRate-0.50) > 1e-6 {
		t.Fatalf("CacheHitRate = %.6f, want 0.50", got.Totals.CacheHitRate)
	}

	// ByModel check: 3 slices, sorted by CostUSD DESC, TotalTokens DESC, Turns DESC, Model ASC.
	// 1. gpt-5.3-codex (codex): cost 1.00, tokens 10000 (share 0.50 / 0.50), source mixed, max LastUsedAt = now-10m
	// 2. claude-sonnet-4.5 (omp): cost 1.00, tokens 9000 (share 0.45 / 0.50), source estimated (unknown+estimated), max LastUsedAt = now-30m
	// 3. claude-sonnet-4.5 (opencode): cost 0.00, tokens 1000 (share 0.05 / 0.00), source unknown
	if len(got.ByModel) != 3 {
		t.Fatalf("expected 3 ByModel slices, got %d: %+v", len(got.ByModel), got.ByModel)
	}
	m0, m1, m2 := got.ByModel[0], got.ByModel[1], got.ByModel[2]
	if m0.Model != "gpt-5.3-codex" || m0.Harness != protocol.HarnessCodex ||
		m0.CostSource != protocol.UsageCostSourceMixed ||
		m0.DisplayName != "GPT-5.3 Codex" ||
		!m0.LastUsedAt.Equal(now.Add(-10*time.Minute)) ||
		math.Abs(m0.TokenShare-0.50) > 1e-6 || math.Abs(m0.CostShare-0.50) > 1e-6 {
		t.Fatalf("unexpected ByModel[0]: %+v", m0)
	}
	if m1.Model != "claude-sonnet-4.5" || m1.Harness != protocol.HarnessOMP ||
		m1.CostSource != protocol.UsageCostSourceEstimated ||
		m1.Brand != protocol.BrandAnthropic ||
		!m1.LastUsedAt.Equal(now.Add(-30*time.Minute)) ||
		math.Abs(m1.TokenShare-0.45) > 1e-6 || math.Abs(m1.CostShare-0.50) > 1e-6 {
		t.Fatalf("unexpected ByModel[1]: %+v", m1)
	}
	if m2.Model != "claude-sonnet-4.5" || m2.Harness != protocol.HarnessOpenCode ||
		m2.CostSource != protocol.UsageCostSourceUnknown ||
		math.Abs(m2.TokenShare-0.05) > 1e-6 || m2.CostShare != 0 {
		t.Fatalf("unexpected ByModel[2]: %+v", m2)
	}

	// ByHarness check: codex ($1.00, 10000), omp ($1.00, 9000), opencode ($0.00, 1000).
	if len(got.ByHarness) != 3 ||
		got.ByHarness[0].Harness != protocol.HarnessCodex ||
		got.ByHarness[0].Brand != protocol.BrandCodex ||
		math.Abs(got.ByHarness[0].TokenShare-0.50) > 1e-6 ||
		math.Abs(got.ByHarness[0].CostShare-0.50) > 1e-6 ||
		got.ByHarness[1].Harness != protocol.HarnessOMP ||
		got.ByHarness[2].Harness != protocol.HarnessOpenCode {
		t.Fatalf("unexpected ByHarness: %+v", got.ByHarness)
	}

	// ByProject check: proj-1 ($1.30, 12000, share 0.60), scratch ($0.70, 8000, share 0.40).
	if len(got.ByProject) != 2 ||
		got.ByProject[0].ProjectID != "proj-1" || got.ByProject[0].TotalTokens != 12000 || math.Abs(got.ByProject[0].TokenShare-0.60) > 1e-6 ||
		got.ByProject[1].ProjectName != "scratch" || got.ByProject[1].TotalTokens != 8000 || math.Abs(got.ByProject[1].TokenShare-0.40) > 1e-6 {
		t.Fatalf("unexpected ByProject: %+v", got.ByProject)
	}

	// Daily check: ascending by Date, 2026-12-12 summed (9 turns, 13000 tokens, $1.30).
	if len(got.Daily) != 3 ||
		got.Daily[0].Date != "2026-12-10" ||
		got.Daily[1].Date != "2026-12-11" ||
		got.Daily[2].Date != "2026-12-12" ||
		got.Daily[2].Turns != 9 || got.Daily[2].TotalTokens != 13000 || math.Abs(got.Daily[2].CostUSD-1.30) > 1e-9 {
		t.Fatalf("unexpected Daily: %+v", got.Daily)
	}

	// RecentSessions check: capped at 20, strictly sorted LastUsedAt DESC, host stamped.
	if len(got.RecentSessions) != 20 {
		t.Fatalf("len(RecentSessions) = %d, want 20", len(got.RecentSessions))
	}
	if got.RecentSessions[0].SessionID != "a-00" || got.RecentSessions[0].HostID != "host-a" {
		t.Fatalf("RecentSessions[0] = %+v, want a-00 on host-a", got.RecentSessions[0])
	}
	if got.RecentSessions[1].SessionID != "b-00" || got.RecentSessions[1].HostID != "host-b" {
		t.Fatalf("RecentSessions[1] = %+v, want b-00 on host-b", got.RecentSessions[1])
	}
	for i := 1; i < len(got.RecentSessions); i++ {
		if got.RecentSessions[i].LastUsedAt.After(got.RecentSessions[i-1].LastUsedAt) {
			t.Fatalf("RecentSessions not sorted descending at index %d: %v > %v",
				i, got.RecentSessions[i].LastUsedAt, got.RecentSessions[i-1].LastUsedAt)
		}
	}
}

func TestFormatCompactTokens(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{-500, "0"},
		{-1, "0"},
		{0, "0"},
		{42, "42"},
		{842, "842"},
		{999, "999"},
		{1_000, "1K"},
		{1_200, "1.2K"},
		{1_500, "1.5K"},
		{12_500, "12.5K"},
		{48_500, "48.5K"},
		{99_900, "99.9K"},
		{99_950, "100K"},
		{100_000, "100K"},
		{999_000, "999K"},
		{999_500, "1M"},
		{1_000_000, "1M"},
		{1_250_000, "1.25M"},
		{14_200_000, "14.2M"},
		{14_000_000, "14M"},
		{100_000_000, "100M"},
		{999_500_000, "1B"},
		{1_000_000_000, "1B"},
		{1_120_000_000, "1.12B"},
		{12_500_000_000, "12.5B"},
		{120_000_000_000, "120B"},
	}
	for _, tc := range cases {
		if got := client.FormatCompactTokens(tc.in); got != tc.want {
			t.Errorf("FormatCompactTokens(%d) = %q, want %q", tc.in, got, tc.want)
		}
		if got := client.FormatCompactTokensForLocale(tc.in, "en-US"); got != tc.want {
			t.Errorf("FormatCompactTokensForLocale(%d, en-US) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFormatCompactTokensForLocaleChineseWanYi(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{-500, "0"},
		{-1, "0"},
		{0, "0"},
		{42, "42"},
		{842, "842"},
		{999, "999"},
		{1_200, "1200"},
		{9_999, "9999"},
		{10_000, "1万"},
		{12_500, "1.25万"},
		{48_500, "4.85万"},
		{99_900, "9.99万"},
		{99_950, "10万"},
		{100_000, "10万"},
		{125_000, "12.5万"},
		{999_000, "99.9万"},
		{999_500, "100万"},
		{1_000_000, "100万"},
		{1_250_000, "125万"},
		{14_200_000, "1420万"},
		{99_990_000, "9999万"},
		{99_995_000, "1亿"},
		{100_000_000, "1亿"},
		{125_000_000, "1.25亿"},
		{999_500_000, "10亿"},
		{1_000_000_000, "10亿"},
		{1_120_000_000, "11.2亿"},
		{12_500_000_000, "125亿"},
		{120_000_000_000, "1200亿"},
	}
	for _, tc := range cases {
		if got := client.FormatCompactTokensForLocale(tc.in, "zh-CN"); got != tc.want {
			t.Errorf("FormatCompactTokensForLocale(%d, zh-CN) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := client.FormatModelRatePerMTokForLocale(3.0, 15.0, "zh-CN"); got != "$3/$15 /百万" {
		t.Errorf("FormatModelRatePerMTokForLocale(zh-CN) = %q, want $3/$15 /百万", got)
	}
	if got := client.FormatModelRatePerMTokForLocale(1.75, 14.0, "en-US"); got != "$1.75/$14 /1M" {
		t.Errorf("FormatModelRatePerMTokForLocale(en-US) = %q, want $1.75/$14 /1M", got)
	}
}

func TestFormatCostUSD(t *testing.T) {
	cases := []struct {
		usd    float64
		source string
		want   string
	}{
		{0, protocol.UsageCostSourceUnknown, "—"},
		{-1.5, protocol.UsageCostSourceUnknown, "—"},
		{math.NaN(), protocol.UsageCostSourceUnknown, "—"},
		{0, protocol.UsageCostSourceEstimated, "$0.00"},
		{0, protocol.UsageCostSourceReported, "$0.00"},
		{0, "", "$0.00"},
		{-0.25, "", "$0.00"},
		{math.Inf(1), "", "$0.00"},
		{0.0001, protocol.UsageCostSourceEstimated, "$0.0001"},
		{0.0042, protocol.UsageCostSourceReported, "$0.0042"},
		{0.01, protocol.UsageCostSourceReported, "$0.01"},
		{12.48, protocol.UsageCostSourceMixed, "$12.48"},
		{999.99, protocol.UsageCostSourceReported, "$999.99"},
		{999.999, protocol.UsageCostSourceReported, "$1,000.00"},
		{1000, protocol.UsageCostSourceReported, "$1,000.00"},
		{1234.56, protocol.UsageCostSourceReported, "$1,234.56"},
		{1234567.89, protocol.UsageCostSourceReported, "$1,234,567.89"},
	}
	for _, tc := range cases {
		if got := client.FormatCostUSD(tc.usd, tc.source); got != tc.want {
			t.Errorf("FormatCostUSD(%v, %q) = %q, want %q", tc.usd, tc.source, got, tc.want)
		}
	}
}

func TestFormatModelRatePerMTokAndMergePricingMetadata(t *testing.T) {
	cases := []struct {
		in   float64
		out  float64
		want string
	}{
		{0, 0, ""},
		{-1, 0, ""},
		{math.NaN(), math.Inf(1), ""},
		{3.0, 15.0, "$3/$15 /1M"},
		{1.75, 14.0, "$1.75/$14 /1M"},
		{0.20, 1.25, "$0.2/$1.25 /1M"},
		{0.05, 0.40, "$0.05/$0.4 /1M"},
		{0.003, 0.012, "$0.003/$0.01 /1M"},
		{0.003, 0.009, "$0.003/$0.009 /1M"},
	}
	for _, tc := range cases {
		if got := client.FormatModelRatePerMTok(tc.in, tc.out); got != tc.want {
			t.Errorf("FormatModelRatePerMTok(%v, %v) = %q, want %q", tc.in, tc.out, got, tc.want)
		}
	}

	t1 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 12, 11, 30, 0, 0, time.UTC)
	merged := client.MergeUsageSummaries(protocol.UsageRange30D, 0, t2,
		protocol.UsageSummaryResult{
			HostID:          "host-a",
			PricingSource:   protocol.UsagePricingSourceBuiltin,
			PricingSyncedAt: &t1,
			ByModel: []protocol.UsageModelBreakdown{{
				Model:              "gemini-4-neon",
				Harness:            protocol.HarnessAntigravity,
				Turns:              2,
				TotalTokens:        10_000,
				CostUSD:            0.05,
				CostSource:         protocol.UsageCostSourceEstimated,
				InputPricePerMTok:  2.5,
				OutputPricePerMTok: 12.0,
				PricingSource:      protocol.UsagePricingSourceBuiltin,
			}},
		},
		protocol.UsageSummaryResult{
			HostID:          "host-b",
			PricingSource:   protocol.UsagePricingSourceOnline,
			PricingSyncedAt: &t2,
			ByModel: []protocol.UsageModelBreakdown{{
				Model:              "gemini-4-neon",
				Harness:            protocol.HarnessAntigravity,
				Turns:              3,
				TotalTokens:        20_000,
				CostUSD:            0.12,
				CostSource:         protocol.UsageCostSourceEstimated,
				InputPricePerMTok:  3.0,
				OutputPricePerMTok: 15.0,
				PricingSource:      protocol.UsagePricingSourceOnline,
			}},
		},
	)
	if merged.PricingSource != protocol.UsagePricingSourceOnline || merged.PricingSyncedAt == nil || !merged.PricingSyncedAt.Equal(t2) {
		t.Fatalf("merged pricing metadata = (%q, %v), want (online, %v)", merged.PricingSource, merged.PricingSyncedAt, t2)
	}
	if len(merged.ByModel) != 1 || merged.ByModel[0].InputPricePerMTok != 3.0 || merged.ByModel[0].OutputPricePerMTok != 15.0 || merged.ByModel[0].PricingSource != protocol.UsagePricingSourceOnline {
		t.Fatalf("merged ByModel pricing metadata unexpected: %+v", merged.ByModel)
	}
}
