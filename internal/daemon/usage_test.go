package daemon_test

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/xinghe98/skein/internal/transport"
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

type quotaMockDriver struct {
	usageMockDriver
	fingerprint string
	freshTTL    time.Duration
	manualFloor time.Duration
	timeout     time.Duration
	fetchFn     func(ctx context.Context) (adapter.QuotaFetchResult, error)
	fetchCalls  atomic.Int32

	mu      sync.Mutex
	handles []*quotaMockLiveHandle
}

var _ adapter.QuotaFetcher = (*quotaMockDriver)(nil)

func (d *quotaMockDriver) QuotaContextFingerprint(context.Context) (string, error) {
	return d.fingerprint, nil
}
func (d *quotaMockDriver) FetchQuotas(ctx context.Context) (adapter.QuotaFetchResult, error) {
	d.fetchCalls.Add(1)
	return d.fetchFn(ctx)
}
func (d *quotaMockDriver) QuotaFreshTTL() time.Duration    { return d.freshTTL }
func (d *quotaMockDriver) QuotaManualFloor() time.Duration { return d.manualFloor }
func (d *quotaMockDriver) QuotaTimeout() time.Duration     { return d.timeout }

func (d *quotaMockDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	model := cfg.Model
	if model == "" {
		model = d.defaultModel
	}
	h := &quotaMockLiveHandle{
		usageMockHandle: usageMockHandle{
			kind:  d.kind,
			cfg:   cfg,
			model: model,
			usage: d.nextUsage,
		},
	}
	d.mu.Lock()
	d.handles = append(d.handles, h)
	d.mu.Unlock()
	return h, nil
}

func (d *quotaMockDriver) latestHandle() *quotaMockLiveHandle {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.handles) == 0 {
		return nil
	}
	return d.handles[len(d.handles)-1]
}

type quotaMockLiveHandle struct {
	usageMockHandle
	quotaMu   sync.Mutex
	onChanged func([]protocol.UsageQuotaEntry)
}

var _ adapter.QuotaLiveObserver = (*quotaMockLiveHandle)(nil)

func (h *quotaMockLiveHandle) SetOnQuotasChanged(fn func([]protocol.UsageQuotaEntry)) {
	h.quotaMu.Lock()
	h.onChanged = fn
	h.quotaMu.Unlock()
}

func (h *quotaMockLiveHandle) pushLiveQuotas(entries []protocol.UsageQuotaEntry) {
	h.quotaMu.Lock()
	fn := h.onChanged
	h.quotaMu.Unlock()
	if fn != nil {
		fn(entries)
	}
}

func TestDaemonUsageQuotasRPCBroadcastAndLiveObserver(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-quotas-e2e")
	repoRoot := initGitRepo(t)

	codexStarted := make(chan struct{}, 2)
	codexRelease := make(chan struct{})
	resetsAt := time.Now().UTC().Add(3 * time.Hour)

	codexDrv := &quotaMockDriver{
		usageMockDriver: usageMockDriver{
			kind:         protocol.HarnessCodex,
			defaultModel: "gpt-5.3-codex",
		},
		fingerprint: "fp-codex-1",
		freshTTL:    5 * time.Minute,
		manualFloor: 15 * time.Second,
		timeout:     5 * time.Second,
		fetchFn: func(fctx context.Context) (adapter.QuotaFetchResult, error) {
			codexStarted <- struct{}{}
			select {
			case <-codexRelease:
			case <-fctx.Done():
				return adapter.QuotaFetchResult{}, fctx.Err()
			}
			now := time.Now().UTC()
			return adapter.QuotaFetchResult{
				ContextHash: "fp-codex-1",
				FetchedAt:   now,
				Entries: []protocol.UsageQuotaEntry{{
					ID:           "codex",
					Harness:      protocol.HarnessCodex,
					Provider:     "openai",
					DisplayName:  "Codex CLI",
					Brand:        protocol.BrandCodex,
					AccountLabel: "dev@example.com",
					Plan:         "Plus",
					Status:       protocol.QuotaStatusReady,
					Source:       protocol.QuotaSourceCodexRPC,
					Windows: []protocol.UsageQuotaWindow{{
						ID:               "5h",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						UsedPercent:      35,
						RemainingPercent: 65,
						HasPercent:       true,
						ResetsAt:         &resetsAt,
						Status:           protocol.QuotaWindowOK,
					}},
					FetchedAt: &now,
				}},
			}, nil
		},
	}

	agyDrv := &quotaMockDriver{
		usageMockDriver: usageMockDriver{
			kind:         protocol.HarnessAntigravity,
			defaultModel: "gemini-3-pro",
		},
		fingerprint: "fp-agy-1",
		freshTTL:    5 * time.Minute,
		manualFloor: 15 * time.Second,
		timeout:     5 * time.Second,
		fetchFn: func(context.Context) (adapter.QuotaFetchResult, error) {
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailAuthRequired,
				Err:  errors.New("agy login required"),
			}
		},
	}

	// Register in non-canonical order (droid, agy, codex) to verify canonical ordering.
	droidDrv := &usageMockDriver{
		kind:         protocol.HarnessDroid,
		defaultModel: "claude-opus-4-6",
	}

	srv, _ := startTestServer(t, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-quotas-e2e",
		HostName:       "quota-box",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{droidDrv, agyDrv, codexDrv},
	})

	// Anti-ban boot guarantee: starting the daemon must trigger ZERO quota probes!
	time.Sleep(100 * time.Millisecond)
	if codexDrv.fetchCalls.Load() != 0 || agyDrv.fetchCalls.Load() != 0 {
		t.Fatalf("daemon boot must never prewarm/poll quotas: codex=%d agy=%d", codexDrv.fetchCalls.Load(), agyDrv.fetchCalls.Load())
	}

	// Connect admin Pool.
	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer pool.Close()
	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}

	// Connect a least-privilege peer connection to verify RBAC + broadcast isolation.
	peerCred, _, err := srv.PeerAuth().IssueForSession("sess-peer-quota", "proj-peer-quota")
	if err != nil {
		t.Fatalf("IssueForSession: %v", err)
	}
	peerStream, err := transport.NewLocalDialer().Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
		Token:       peerCred.Token,
	})
	if err != nil {
		t.Fatalf("dial peer: %v", err)
	}
	peerNotifs := make(chan string, 16)
	peerConn := client.NewRPCConn(peerStream, func(method string, _ json.RawMessage) {
		peerNotifs <- method
	}, nil)
	defer func() { _ = peerConn.Close() }()

	var peerHS protocol.AuthHandshakeResponse
	if err := peerConn.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         peerCred.Token,
		ClientName:    "peer-quota-test",
		ClientVersion: "0.1.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &peerHS); err != nil {
		t.Fatalf("peer handshake: %v", err)
	}

	// Peer calling usage.quotas MUST be rejected with ErrUnauthorized.
	if err := peerConn.Call(ctx, protocol.MethodUsageQuotas, protocol.UsageQuotasParams{}, nil); !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for peer usage.quotas, got %v", err)
	}

	// Admin calling usage.quotas with invalid harness MUST return CodeInvalidParams.
	if _, err := pool.GetUsageQuotas(ctx, hs.Host.ID, protocol.UsageQuotasParams{Harness: "bogus"}); err == nil {
		t.Fatalf("expected error for invalid harness")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams, got %T (%v)", err, err)
		}
	}

	// Admin invokes usage.quotas -> returns immediately (non-blocking) in canonical order: codex -> agy -> droid.
	initial, err := pool.GetUsageQuotas(ctx, hs.Host.ID, protocol.UsageQuotasParams{})
	if err != nil {
		t.Fatalf("GetUsageQuotas: %v", err)
	}
	if !initial.Refreshing || len(initial.Entries) != 3 {
		t.Fatalf("expected 3 entries with refreshing=true, got refreshing=%v len=%d entries=%+v", initial.Refreshing, len(initial.Entries), initial.Entries)
	}
	if initial.Entries[0].Harness != protocol.HarnessCodex || initial.Entries[1].Harness != protocol.HarnessAntigravity || initial.Entries[2].Harness != protocol.HarnessDroid {
		t.Fatalf("unexpected canonical harness order: [%s, %s, %s]", initial.Entries[0].Harness, initial.Entries[1].Harness, initial.Entries[2].Harness)
	}
	if initial.Entries[0].Status != protocol.QuotaStatusLoading || initial.Entries[2].Status != protocol.QuotaStatusUnsupported {
		t.Fatalf("unexpected initial statuses: codex=%q droid=%q", initial.Entries[0].Status, initial.Entries[2].Status)
	}

	// Release codex probe -> NotifyUsageQuotasUpdated broadcasts to admin Pool and updates HostState.UsageQuotas!
	<-codexStarted
	close(codexRelease)

	deadline := time.Now().Add(5 * time.Second)
	var projected *protocol.UsageQuotasResult
	for time.Now().Before(deadline) {
		snap := pool.Snapshot()
		if hState, ok := snap.HostByID(hs.Host.ID); ok && hState.UsageQuotas != nil && !hState.UsageQuotas.Refreshing {
			foundCodexReady := false
			foundAgyAuth := false
			for _, e := range hState.UsageQuotas.Entries {
				if e.Harness == protocol.HarnessCodex && e.Status == protocol.QuotaStatusReady {
					foundCodexReady = true
				}
				if e.Harness == protocol.HarnessAntigravity && e.Status == protocol.QuotaStatusAuthRequired {
					foundAgyAuth = true
				}
			}
			if foundCodexReady && foundAgyAuth {
				projected = hState.UsageQuotas
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if projected == nil {
		t.Fatalf("timed out waiting for NotifyUsageQuotasUpdated projection on admin Pool")
	}
	if projected.Entries[0].AccountLabel != "d***@example.com" || projected.Entries[0].Windows[0].RemainingPercent != 65 {
		t.Fatalf("unexpected projected codex quota: %+v", projected.Entries[0])
	}

	// Start a live codex session and push a real-time QuotaLiveObserver update -> admin gets push with 0 extra FetchQuotas calls!
	proj, err := pool.OpenProject(ctx, hs.Host.ID, repoRoot, "quota-proj")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	if _, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		Title:      "Live Quota Thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	liveHandle := codexDrv.latestHandle()
	if liveHandle == nil {
		t.Fatalf("expected live codex handle")
	}

	callsBeforeLive := codexDrv.fetchCalls.Load()
	liveHandle.pushLiveQuotas([]protocol.UsageQuotaEntry{{
		ID:      "codex",
		Harness: protocol.HarnessCodex,
		Status:  protocol.QuotaStatusReady,
		Source:  protocol.QuotaSourceCodexLive,
		Windows: []protocol.UsageQuotaWindow{{
			ID:               "5h",
			Label:            "5h",
			WindowKind:       protocol.QuotaWindowKind5H,
			UsedPercent:      72,
			RemainingPercent: 28,
			HasPercent:       true,
			ResetsAt:         &resetsAt,
			Status:           protocol.QuotaWindowOK,
		}},
	}})

	liveUpdated := false
	liveDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(liveDeadline) {
		snap := pool.Snapshot()
		if hState, ok := snap.HostByID(hs.Host.ID); ok && hState.UsageQuotas != nil {
			for _, e := range hState.UsageQuotas.Entries {
				if e.Harness == protocol.HarnessCodex && len(e.Windows) == 1 && e.Windows[0].RemainingPercent == 28 && e.Source == protocol.QuotaSourceCodexLive {
					if e.AccountLabel != "d***@example.com" {
						t.Fatalf("live push lost existing masked AccountLabel: %+v", e)
					}
					liveUpdated = true
					break
				}
			}
		}
		if liveUpdated {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !liveUpdated {
		t.Fatalf("timed out waiting for QuotaLiveObserver push to reach admin Pool HostState.UsageQuotas")
	}
	if codexDrv.fetchCalls.Load() != callsBeforeLive {
		t.Fatalf("live quota push must not spawn FetchQuotas: before=%d after=%d", callsBeforeLive, codexDrv.fetchCalls.Load())
	}

	// Verify peer connection NEVER received NotifyUsageQuotasUpdated across both probe and live pushes!
	drainDeadline := time.After(150 * time.Millisecond)
	for {
		select {
		case m := <-peerNotifs:
			if m == protocol.NotifyUsageQuotasUpdated {
				t.Fatalf("peer connection must NEVER receive %s", protocol.NotifyUsageQuotasUpdated)
			}
		case <-drainDeadline:
			return
		}
	}
}
