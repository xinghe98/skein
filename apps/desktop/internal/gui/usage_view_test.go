package gui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

func usageTestClickRole(t *testing.T, tt *ui.Tester, role ui.AccessRole, name string) {
	t.Helper()
	acc, ok := tt.AccessByRole(role, name)
	if !ok || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
		t.Fatalf("missing clickable %v %q; access=%+v texts=%v", role, name, tt.AccessAll(), tt.Texts())
	}
	tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
}

func usageTestWaitFor(t *testing.T, tt *ui.Tester, timeout time.Duration, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	tt.Frame()
	if !cond() {
		t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
	}
}

func assertUsageReactiveHygieneClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Errorf("detected %d static effects reading no signals:\n%v", len(s), s)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}

func TestUsageEntryPoints(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 900, ui.TesterOptions{Now: baseNow})
	tt.Frame()

	// 1. Entry via ActionRegistry actionUsageOpen
	if err := app.vim.Registry().Execute(actionUsageOpen, nil); err != nil {
		t.Fatalf("execute %s: %v", actionUsageOpen, err)
	}
	tt.Frame()
	if !app.settingsOpen || app.settingsPage != settingsPageUsage {
		t.Fatalf("actionUsageOpen: settingsOpen=%v settingsPage=%q, want true/%q", app.settingsOpen, app.settingsPage, settingsPageUsage)
	}
	if !tt.HasText("Local usage recorded by Skein") {
		t.Fatalf("expected Usage subtitle after actionUsageOpen; texts=%v", tt.Texts())
	}
	app.closeSettings()
	tt.Frame()

	// 2. Entry via sidebar footer button btn-sidebar-usage
	usageTestClickRole(t, tt, ui.RoleButton, "Usage")
	tt.Frame()
	if !app.settingsOpen || app.settingsPage != settingsPageUsage {
		t.Fatalf("sidebar Usage click: settingsOpen=%v settingsPage=%q", app.settingsOpen, app.settingsPage)
	}
	app.closeSettings()
	tt.Frame()

	// 3. Entry via command bar (:usage, :tokens, :cost) + autocomplete
	cands := app.commandCompletionCandidates("us")
	foundUsageCand := false
	for _, c := range cands {
		if c == "usage" {
			foundUsageCand = true
			break
		}
	}
	if !foundUsageCand {
		t.Fatalf("expected 'usage' in command completions for 'us', got %v", cands)
	}
	for _, cmd := range []string{":usage", ":tokens", ":cost"} {
		app.openCommandBar()
		tt.Frame()
		app.executeCommandLine(cmd)
		tt.Frame()
		if !app.settingsOpen || app.settingsPage != settingsPageUsage {
			t.Fatalf("command %q: settingsOpen=%v settingsPage=%q", cmd, app.settingsOpen, app.settingsPage)
		}
		if app.commandOpen {
			t.Fatalf("command %q left command bar open", cmd)
		}
		app.closeSettings()
		tt.Frame()
	}

	// 4. Entry via Settings nav tab (from General -> Usage)
	app.openSettings(settingsPageGeneral)
	tt.Frame()
	usageTestClickRole(t, tt, ui.RoleTab, "Usage")
	tt.Frame()
	if app.settingsPage != settingsPageUsage {
		t.Fatalf("clicking Settings nav tab Usage: settingsPage=%q, want %q", app.settingsPage, settingsPageUsage)
	}

	// 5. Settings search catalog matches Usage keywords
	app.settingsQuery.Set("spend")
	tt.Frame()
	if !tt.HasText("Usage →") {
		t.Fatalf("expected Usage search result for 'spend'; texts=%v", tt.Texts())
	}
	app.settingsQuery.Set("")
	tt.Frame()

	assertUsageReactiveHygieneClean(t, tt)
}

func TestUsageViewSampleBilingualFiltersChartAndEmptyState(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 1200, ui.TesterOptions{Now: baseNow})

	app.openSettings(settingsPageUsage)
	tt.Frame()

	// Verify en-US KPI cards, chart, breakdowns, unit pricing rates, and footnote
	for _, want := range []string{
		"Usage",
		"Spend",
		"Total Tokens",
		"Activity",
		"Daily Activity",
		"By Model",
		"By Harness",
		"By Project",
		"Recent Sessions",
		"Claude Opus 4.6",
		"GPT-5.3 Codex",
		"$5/$25 /1M",
		"$1.75/$14 /1M",
		"$3/$15 /1M",
		"Aggregated strictly from local Skein turn logs",
	} {
		if !tt.HasText(want) {
			t.Fatalf("en-US Usage view missing %q; texts=%v", want, tt.Texts())
		}
	}
	if app.usageSummary == nil || app.usageSummary.PricingSource != protocol.UsagePricingSourceOnline {
		t.Fatalf("expected sample usageSummary.PricingSource=%q, got %+v", protocol.UsagePricingSourceOnline, app.usageSummary)
	}
	for _, mb := range app.usageSummary.ByModel {
		if mb.InputPricePerMTok <= 0 || mb.OutputPricePerMTok <= 0 || mb.PricingSource != protocol.UsagePricingSourceOnline {
			t.Fatalf("expected populated model pricing on sample breakdown %q, got %+v", mb.Model, mb)
		}
	}

	// Snapshot 30d totals and verify time range switching changes metrics
	tokens30d := app.usageSummary.Totals.TotalTokens
	usageTestClickRole(t, tt, ui.RoleRadio, "Today")
	tt.Frame()
	if app.usageRange != protocol.UsageRangeToday {
		t.Fatalf("usageRange = %q, want today", app.usageRange)
	}
	if app.usageSummary.Totals.TotalTokens >= tokens30d {
		t.Fatalf("expected Today tokens (%d) < 30d tokens (%d)", app.usageSummary.Totals.TotalTokens, tokens30d)
	}
	if len(app.usageSummary.Daily) != 1 {
		t.Fatalf("expected 1 daily point for Today, got %d", len(app.usageSummary.Daily))
	}

	usageTestClickRole(t, tt, ui.RoleRadio, "7d")
	tt.Frame()
	if app.usageRange != protocol.UsageRange7D || len(app.usageSummary.Daily) != 7 {
		t.Fatalf("7d range unexpected: range=%q daily=%d", app.usageRange, len(app.usageSummary.Daily))
	}

	usageTestClickRole(t, tt, ui.RoleRadio, "All")
	tt.Frame()
	if app.usageRange != protocol.UsageRangeAll || app.usageSummary.Totals.TotalTokens <= tokens30d {
		t.Fatalf("All range unexpected: range=%q tokens=%d (30d=%d)", app.usageRange, app.usageSummary.Totals.TotalTokens, tokens30d)
	}

	// Toggle chart metric Tokens -> Cost and verify peak label switches to USD
	usageTestClickRole(t, tt, ui.RoleRadio, "Cost")
	tt.Frame()
	if app.usageChartMetric != "cost" {
		t.Fatalf("usageChartMetric = %q, want cost", app.usageChartMetric)
	}
	if !tt.HasText("Peak $") {
		t.Fatalf("expected Peak $ label in cost chart mode; texts=%v", tt.Texts())
	}
	usageTestClickRole(t, tt, ui.RoleRadio, "Tokens")
	tt.Frame()
	if app.usageChartMetric != "tokens" {
		t.Fatalf("usageChartMetric = %q, want tokens", app.usageChartMetric)
	}

	// Filter by harness (Codex) -> only Codex models remain
	usageTestClickRole(t, tt, ui.RoleRadio, "Codex")
	tt.Frame()
	if app.usageHarnessFilter != protocol.HarnessCodex {
		t.Fatalf("usageHarnessFilter = %q, want codex", app.usageHarnessFilter)
	}
	if !tt.HasText("GPT-5.3 Codex") || tt.HasText("Claude Opus 4.6") {
		t.Fatalf("Codex filter should show GPT-5.3 Codex and hide Claude Opus 4.6; texts=%v", tt.Texts())
	}
	// Filter by harness (Droid) -> only Droid sessions/models remain
	usageTestClickRole(t, tt, ui.RoleRadio, "Droid")
	tt.Frame()
	if app.usageHarnessFilter != protocol.HarnessDroid {
		t.Fatalf("usageHarnessFilter = %q, want droid", app.usageHarnessFilter)
	}
	if !tt.HasText("Claude Sonnet 4.5") || tt.HasText("GPT-5.3 Codex") {
		t.Fatalf("Droid filter should show Claude Sonnet 4.5 and hide GPT-5.3 Codex; texts=%v", tt.Texts())
	}
	// Reset harness filter back to All
	app.setUsageHarnessFilter("")
	tt.Frame()

	// Switch to zh-CN and verify bilingual Usage copy & Chinese 万/百万 units
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	for _, want := range []string{
		"用量统计",
		"花费",
		"Token 总量",
		"使用情况",
		"每日趋势",
		"按模型",
		"按引擎",
		"按项目",
		"最近会话",
		"万",
		"$5/$25 /百万",
	} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN Usage view missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Switch back to en-US and verify empty state card
	app.localeOverride = "en-US"
	app.usageSummary = &protocol.UsageSummaryResult{
		Range: protocol.UsageRange30D,
		To:    baseNow,
	}
	app.usageLoading = false
	app.usageErr = ""
	app.notifyAll()
	tt.Frame()
	if !tt.HasText("No local usage recorded yet") {
		t.Fatalf("expected empty state card when totals.turns == 0; texts=%v", tt.Texts())
	}

	// Restore sample summary and click a recent session row to jump to that thread
	app.refreshUsageSummaryAsync()
	tt.Frame()
	if app.activeThreadID == "sess-mygo-smoke" {
		t.Fatalf("precondition failed: activeThreadID should not already be sess-mygo-smoke")
	}
	app.openUsageRecentSession("sess-mygo-smoke")
	tt.Frame()
	if app.settingsOpen {
		t.Fatalf("expected Settings to close after opening recent session")
	}
	if app.activeThreadID != "sess-mygo-smoke" {
		t.Fatalf("activeThreadID = %q, want sess-mygo-smoke", app.activeThreadID)
	}

	// Multi-host filter pills appear when >1 host exists
	app.hosts = []client.HostState{
		{Host: protocol.HostInfo{ID: "host-a", Name: "Workstation", Connected: true}},
		{Host: protocol.HostInfo{ID: "host-b", Name: "BuildBox", Connected: true}},
	}
	app.openSettings(settingsPageUsage)
	tt.Frame()
	if !tt.HasText("All Hosts") || !tt.HasText("Workstation") || !tt.HasText("BuildBox") {
		t.Fatalf("expected multi-host filter pills when len(hosts)>1; texts=%v", tt.Texts())
	}

	assertUsageReactiveHygieneClean(t, tt)
}

type usageTestMockDriver struct {
	kind         protocol.HarnessKind
	defaultModel string
	usage        protocol.TokenUsage
}

func (d *usageTestMockDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *usageTestMockDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: string(d.kind),
		Available:   true,
		Version:     "1.0.0",
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

func (d *usageTestMockDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	m := cfg.Model
	if m == "" {
		m = d.defaultModel
	}
	return &usageTestMockHandle{
		kind:  d.kind,
		cfg:   cfg,
		model: m,
		usage: d.usage,
	}, nil
}

type usageTestMockHandle struct {
	kind  protocol.HarnessKind
	cfg   adapter.SessionConfig
	mu    sync.Mutex
	model string
	usage protocol.TokenUsage
}

var (
	_ adapter.SessionHandle       = (*usageTestMockHandle)(nil)
	_ adapter.ActiveModelProvider = (*usageTestMockHandle)(nil)
)

func (h *usageTestMockHandle) Kind() protocol.HarnessKind { return h.kind }
func (h *usageTestMockHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{CanSteer: true, SupportsModelSwitch: true, SupportsCancel: true}
}
func (h *usageTestMockHandle) ActiveModel() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.model
}
func (h *usageTestMockHandle) SetModel(_ context.Context, modelID string) error {
	h.mu.Lock()
	h.model = modelID
	h.mu.Unlock()
	return nil
}
func (h *usageTestMockHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }
func (h *usageTestMockHandle) SteerTurn(context.Context, adapter.SteerRequest) error    { return nil }
func (h *usageTestMockHandle) CancelTurn(context.Context, string) error                 { return nil }
func (h *usageTestMockHandle) Close() error                                             { return nil }

func (h *usageTestMockHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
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
			Content:   "usage-live-done: " + req.Prompt,
		})
		_ = h.cfg.Sink.Emit(context.Background(), protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
			DurationMs: 250,
			Usage:      &u,
		})
	}()
	return nil
}

func initUsageTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "usage-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.email", "usage-test@skein.local")
	runGit("config", "user.name", "Skein Usage Test")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# usage test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "init")
	return dir
}

func TestUsageViewLiveDaemonIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repoRoot := initUsageTestGitRepo(t)
	homeDir := filepath.Join(t.TempDir(), "daemon-usage-home")

	codexDrv := &usageTestMockDriver{
		kind:         protocol.HarnessCodex,
		defaultModel: "gpt-5.3-codex",
		usage: protocol.TokenUsage{
			InputTokens:  12_000,
			OutputTokens: 3_000,
			CachedTokens: 6_000,
		},
	}
	ompDrv := &usageTestMockDriver{
		kind:         protocol.HarnessOMP,
		defaultModel: "anthropic/claude-opus-4-6",
		usage: protocol.TokenUsage{
			InputTokens:  8_000,
			OutputTokens: 2_000,
			CachedTokens: 10_000,
			CostUSD:      0.42,
		},
	}
	droidDrv := &usageTestMockDriver{
		kind:         protocol.HarnessDroid,
		defaultModel: "anthropic/claude-sonnet-4-5",
		usage: protocol.TokenUsage{
			InputTokens:  6_000,
			OutputTokens: 1_500,
			CachedTokens: 4_000,
			CostUSD:      0.19,
		},
	}

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-usage-live",
		HostName:       "usage-box",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{codexDrv, ompDrv, droidDrv},
	})
	if err != nil {
		t.Fatalf("daemon.NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	defer func() {
		shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shCancel()
		_ = srv.Shutdown(shCtx)
	}()

	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer pool.Close()

	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}

	proj, err := pool.OpenProject(ctx, hs.Host.ID, repoRoot, "usage-live-proj")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	sessCodex, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Live Codex Usage Thread",
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5.3-codex",
	})
	if err != nil {
		t.Fatalf("CreateSession codex: %v", err)
	}
	sessOMP, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Live OMP Usage Thread",
		Harness:   protocol.HarnessOMP,
		Model:     "anthropic/claude-opus-4-6",
	})
	if err != nil {
		t.Fatalf("CreateSession omp: %v", err)
	}
	sessDroid, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Live Droid Usage Thread",
		Harness:   protocol.HarnessDroid,
		Model:     "anthropic/claude-sonnet-4-5",
	})
	if err != nil {
		t.Fatalf("CreateSession droid: %v", err)
	}

	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessCodex.ID,
		Prompt:    "Compute codex usage",
	}, "cmsg_usage_codex_1"); err != nil {
		t.Fatalf("StartTurn codex: %v", err)
	}
	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessOMP.ID,
		Prompt:    "Compute omp usage",
	}, "cmsg_usage_omp_1"); err != nil {
		t.Fatalf("StartTurn omp: %v", err)
	}
	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sessDroid.ID,
		Prompt:    "Compute droid usage",
	}, "cmsg_usage_droid_1"); err != nil {
		t.Fatalf("StartTurn droid: %v", err)
	}

	// Wait until skeind persists all three turn usage records
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sum, sumErr := pool.GetUsageSummary(ctx, hs.Host.ID, protocol.UsageSummaryParams{Range: protocol.UsageRange30D})
		if sumErr == nil && sum.Totals.Turns >= 3 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1200)
	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return app.findThreadByID(sessCodex.ID) != nil &&
			app.findThreadByID(sessOMP.ID) != nil &&
			app.findThreadByID(sessDroid.ID) != nil
	}, "live sessions projected into GUI")

	// Open Usage page and wait for live usage.summary RPC to arrive and render
	app.openSettings(settingsPageUsage)
	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return !app.usageLoading &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 3 &&
			tt.HasText("gpt-5.3-codex") &&
			tt.HasText("anthropic/claude-opus-4-6") &&
			tt.HasText("anthropic/claude-sonnet-4-5") &&
			tt.HasText("usage-live-proj") &&
			tt.HasText("Live OMP Usage Thread") &&
			tt.HasText("Live Droid Usage Thread")
	}, "live daemon usage summary rendered in Usage page")

	// Verify reported + estimated spend subline, compact token totals, and model unit pricing rendered
	if !tt.HasText("$0.61") {
		t.Fatalf("expected reported $0.61 ($0.42+$0.19) cost in live Usage view; texts=%v", tt.Texts())
	}
	if !tt.HasText("3 turns") {
		t.Fatalf("expected '3 turns' in live Usage view; texts=%v", tt.Texts())
	}
	for _, wantRate := range []string{"$1.75/$14 /1M", "$5/$25 /1M", "$3/$15 /1M"} {
		if !tt.HasText(wantRate) {
			t.Fatalf("expected unit pricing %q in live Usage view; texts=%v", wantRate, tt.Texts())
		}
	}

	// Clicking Refresh triggers an explicit pricing re-sync reload cleanly
	seqBeforeRefresh := app.usageReqSeq
	usageTestClickRole(t, tt, ui.RoleButton, "Refresh")
	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return app.usageReqSeq > seqBeforeRefresh &&
			!app.usageLoading &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 3 &&
			tt.HasText("$1.75/$14 /1M")
	}, "live daemon usage refresh reload")

	// Filter live query by Droid harness and verify daemon returns only 1 Droid turn
	usageTestClickRole(t, tt, ui.RoleRadio, "Droid")
	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return !app.usageLoading &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 1 &&
			tt.HasText("anthropic/claude-sonnet-4-5") &&
			!tt.HasText("gpt-5.3-codex") &&
			!tt.HasText("anthropic/claude-opus-4-6")
	}, "live daemon Droid-filtered usage summary")

	// Filter live query by OMP harness and verify daemon returns only 1 turn
	usageTestClickRole(t, tt, ui.RoleRadio, "OMP")
	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return !app.usageLoading &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 1 &&
			tt.HasText("anthropic/claude-opus-4-6") &&
			!tt.HasText("gpt-5.3-codex")
	}, "live daemon OMP-filtered usage summary")

	// Verify jumping from Recent Sessions activates the live session and closes Settings
	usageTestClickRole(t, tt, ui.RoleButton, "Live OMP Usage Thread")
	tt.Frame()
	if app.settingsOpen {
		t.Fatalf("expected Settings to close after clicking live recent session")
	}
	if app.activeThreadID != sessOMP.ID {
		t.Fatalf("activeThreadID = %q, want %q", app.activeThreadID, sessOMP.ID)
	}

	if strings.TrimSpace(app.usageErr) != "" {
		t.Fatalf("unexpected usageErr = %q", app.usageErr)
	}
	assertUsageReactiveHygieneClean(t, tt)
}
