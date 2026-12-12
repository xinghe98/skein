package daemon_test

import (
	"context"
	"math"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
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
