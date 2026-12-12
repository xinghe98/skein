package daemon_test

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/pricing"
	"github.com/xinghe98/skein/pkg/protocol"
)

type usageMockDriver struct {
	kind         protocol.HarnessKind
	defaultModel string
	nextUsage    protocol.TokenUsage
}

func (d *usageMockDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *usageMockDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "Usage Mock " + string(d.kind),
		Available:   true,
		Version:     "1.0.0",
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

func (d *usageMockDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	model := cfg.Model
	if model == "" {
		model = d.defaultModel
	}
	return &usageMockHandle{
		kind:  d.kind,
		cfg:   cfg,
		model: model,
		usage: d.nextUsage,
	}, nil
}

type usageMockHandle struct {
	kind  protocol.HarnessKind
	cfg   adapter.SessionConfig
	mu    sync.Mutex
	model string
	usage protocol.TokenUsage
}

var (
	_ adapter.SessionHandle       = (*usageMockHandle)(nil)
	_ adapter.ActiveModelProvider = (*usageMockHandle)(nil)
)

func (h *usageMockHandle) Kind() protocol.HarnessKind { return h.kind }
func (h *usageMockHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{CanSteer: true, SupportsModelSwitch: true, SupportsCancel: true}
}
func (h *usageMockHandle) ActiveModel() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.model
}
func (h *usageMockHandle) SetModel(_ context.Context, modelID string) error {
	h.mu.Lock()
	h.model = modelID
	h.mu.Unlock()
	return nil
}
func (h *usageMockHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }
func (h *usageMockHandle) SteerTurn(context.Context, adapter.SteerRequest) error    { return nil }
func (h *usageMockHandle) CancelTurn(context.Context, string) error                 { return nil }
func (h *usageMockHandle) Close() error                                             { return nil }

func (h *usageMockHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	h.mu.Lock()
	u := h.usage
	h.mu.Unlock()
	go func() {
		_ = h.cfg.Sink.Emit(context.Background(), protocol.EventTurnStarted, req.TurnID, protocol.TurnStartedPayload{
			TurnID:  req.TurnID,
			Prompt:  req.Prompt,
			Harness: h.kind,
		})
		_ = h.cfg.Sink.Emit(context.Background(), protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg-" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   "Done",
		})
		_ = h.cfg.Sink.Emit(context.Background(), protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
			DurationMs: 420,
			Usage:      &u,
		})
	}()
	return nil
}

func TestDaemonUsageRecordingSummaryAndDeleteDurability(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	repoRoot := initGitRepo(t)

	codexDrv := &usageMockDriver{
		kind:         protocol.HarnessCodex,
		defaultModel: "gpt-5.3-codex",
		nextUsage: protocol.TokenUsage{
			InputTokens:     2000,
			OutputTokens:    500,
			ReasoningTokens: 150,
			CachedTokens:    800,
		},
	}
	ompDrv := &usageMockDriver{
		kind:         protocol.HarnessOMP,
		defaultModel: "anthropic/claude-sonnet-4-5",
		nextUsage: protocol.TokenUsage{
			InputTokens:      1000,
			OutputTokens:     400,
			CachedTokens:     3000,
			CacheWriteTokens: 500,
			CostUSD:          0.0325,
			CostSource:       protocol.UsageCostSourceReported,
		},
	}

	_, _ = startTestServer(t, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-usage-e2e",
		HostName:       "usage-box",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{codexDrv, ompDrv},
	})

	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer pool.Close()

	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}

	proj, err := pool.OpenProject(ctx, hs.Host.ID, repoRoot, "usage-proj")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	wts, err := pool.ListWorktrees(ctx, hs.Host.ID, proj.ID)
	if err != nil || len(wts) == 0 {
		t.Fatalf("ListWorktrees: %v (len=%d)", err, len(wts))
	}

	// 1. Codex session created with empty Model -> resolves default via ActiveModelProvider!
	sessCodex, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wts[0].ID,
		Title:      "Codex default model thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil {
		t.Fatalf("CreateSession codex: %v", err)
	}
	if sessCodex.Model != "gpt-5.3-codex" {
		t.Fatalf("expected default model resolved to gpt-5.3-codex, got %q", sessCodex.Model)
	}

	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessCodex.ID,
		Prompt:    "run codex turn",
	}, ""); err != nil {
		t.Fatalf("StartTurn codex: %v", err)
	}

	// 2. OMP session with reported exact USD cost.
	sessOMP, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wts[0].ID,
		Title:      "OMP reported cost thread",
		Harness:    protocol.HarnessOMP,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil {
		t.Fatalf("CreateSession omp: %v", err)
	}
	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessOMP.ID,
		Prompt:    "run omp turn",
	}, ""); err != nil {
		t.Fatalf("StartTurn omp: %v", err)
	}

	// Wait until both turns are recorded in usage.summary.
	var summary protocol.UsageSummaryResult
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		summary, err = pool.GetUsageSummary(ctx, hs.Host.ID, protocol.UsageSummaryParams{
			Range:                 protocol.UsageRangeToday,
			TimezoneOffsetMinutes: 480,
		})
		if err == nil && summary.Totals.Turns >= 2 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("GetUsageSummary: %v", err)
	}
	if summary.Totals.Turns != 2 || summary.Totals.Sessions != 2 {
		t.Fatalf("unexpected totals: %+v", summary.Totals)
	}
	// Codex effective total = 2000 + 500 = 2500; OMP effective total = 1000 + 400 + 3000 + 500 = 4900 => 7400
	if summary.Totals.TotalTokens != 7400 {
		t.Fatalf("TotalTokens = %d, want 7400", summary.Totals.TotalTokens)
	}
	if math.Abs(summary.Totals.ReportedCostUSD-0.0325) > 1e-6 {
		t.Fatalf("ReportedCostUSD = %.6f, want 0.0325", summary.Totals.ReportedCostUSD)
	}
	if summary.Totals.EstimatedCostUSD <= 0 {
		t.Fatalf("expected positive EstimatedCostUSD for gpt-5.3-codex, got %.6f", summary.Totals.EstimatedCostUSD)
	}
	if len(summary.ByModel) != 2 || len(summary.ByHarness) != 2 || len(summary.ByProject) != 1 {
		t.Fatalf("unexpected breakdowns: models=%d harnesses=%d projects=%d", len(summary.ByModel), len(summary.ByHarness), len(summary.ByProject))
	}

	// 3. Deleting a session MUST NOT wipe local historical usage statistics!
	if err := pool.DeleteSession(ctx, hs.Host.ID, sessCodex.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	afterDelete, err := pool.GetUsageSummary(ctx, hs.Host.ID, protocol.UsageSummaryParams{
		Range:                 protocol.UsageRangeToday,
		TimezoneOffsetMinutes: 480,
	})
	if err != nil {
		t.Fatalf("GetUsageSummary after delete: %v", err)
	}
	if afterDelete.Totals.Turns != 2 || afterDelete.Totals.TotalTokens != 7400 {
		t.Fatalf("usage history lost after session delete: %+v", afterDelete.Totals)
	}
}

func TestDaemonUsageAutoCalculatesCostFromOnlinePricingAndRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var tierVersion atomic.Int32
	tierVersion.Store(1)

	priceSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/openrouter" {
			if tierVersion.Load() == 1 {
				_, _ = w.Write([]byte(`{
					"data": [{
						"id": "acme/nebula-coder-7",
						"pricing": {
							"prompt": "0.000004",
							"completion": "0.000020",
							"input_cache_read": "0.0000004"
						}
					}]
				}`))
			} else {
				_, _ = w.Write([]byte(`{
					"data": [{
						"id": "acme/nebula-coder-7",
						"pricing": {
							"prompt": "0.000006",
							"completion": "0.000030",
							"input_cache_read": "0.0000006"
						}
					}]
				}`))
			}
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer priceSrv.Close()

	homeDir := filepath.Join(t.TempDir(), "skein-online-pricing-home")
	repoRoot := initGitRepo(t)
	pricingMgr := pricing.NewManager(pricing.Config{
		HomeDir:       homeDir,
		OpenRouterURL: priceSrv.URL + "/openrouter",
		HTTPClient:    priceSrv.Client(),
	})
	defer pricingMgr.Close()

	agyDrv := &usageMockDriver{
		kind:         protocol.HarnessAntigravity,
		defaultModel: "acme/nebula-coder-7-xhigh",
		nextUsage: protocol.TokenUsage{
			InputTokens:  100_000,
			OutputTokens: 25_000,
			CachedTokens: 50_000,
		},
	}

	_, _ = startTestServer(t, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-pricing-e2e",
		HostName:       "pricing-box",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{agyDrv},
		PricingManager: pricingMgr,
	})

	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer pool.Close()

	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}
	proj, err := pool.OpenProject(ctx, hs.Host.ID, repoRoot, "pricing-proj")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	sess, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Online Pricing Thread",
		Harness:   protocol.HarnessAntigravity,
		Model:     "acme/nebula-coder-7-xhigh",
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "calculate online cost",
	}, ""); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	var sum1 protocol.UsageSummaryResult
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sum1, err = pool.GetUsageSummary(ctx, hs.Host.ID, protocol.UsageSummaryParams{
			Range: protocol.UsageRangeToday,
		})
		if err == nil && sum1.Totals.Turns >= 1 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("GetUsageSummary v1: %v", err)
	}
	// v1 rates: 100K*$4/M ($0.40) + 50K*$0.4/M ($0.02) + 25K*$20/M ($0.50) = $0.92.
	if sum1.PricingSource != protocol.UsagePricingSourceOnline || sum1.PricingSyncedAt == nil {
		t.Fatalf("expected online pricing metadata, got source=%q syncedAt=%v", sum1.PricingSource, sum1.PricingSyncedAt)
	}
	if math.Abs(sum1.Totals.EstimatedCostUSD-0.92) > 1e-6 || sum1.Totals.UnpricedTurns != 0 {
		t.Fatalf("v1 totals = %+v, want EstimatedCostUSD=0.92 UnpricedTurns=0", sum1.Totals)
	}
	if len(sum1.ByModel) != 1 || sum1.ByModel[0].InputPricePerMTok != 4.0 || sum1.ByModel[0].OutputPricePerMTok != 20.0 {
		t.Fatalf("v1 ByModel unit pricing mismatch: %+v", sum1.ByModel)
	}

	// Upstream internet pricing changes -> RefreshPricing: true immediately recalculates historical cost!
	tierVersion.Store(2)
	sum2, err := pool.GetUsageSummary(ctx, hs.Host.ID, protocol.UsageSummaryParams{
		Range:          protocol.UsageRangeToday,
		RefreshPricing: true,
	})
	if err != nil {
		t.Fatalf("GetUsageSummary v2 force refresh: %v", err)
	}
	// v2 rates: 100K*$6/M ($0.60) + 50K*$0.6/M ($0.03) + 25K*$30/M ($0.75) = $1.38.
	if math.Abs(sum2.Totals.EstimatedCostUSD-1.38) > 1e-6 {
		t.Fatalf("v2 EstimatedCostUSD = %.6f, want 1.38 after RefreshPricing", sum2.Totals.EstimatedCostUSD)
	}
	if len(sum2.ByModel) != 1 || sum2.ByModel[0].InputPricePerMTok != 6.0 || sum2.ByModel[0].OutputPricePerMTok != 30.0 {
		t.Fatalf("v2 ByModel unit pricing mismatch: %+v", sum2.ByModel)
	}
}
