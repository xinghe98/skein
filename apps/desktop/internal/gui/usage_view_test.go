package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/transport"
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

// usageHasDrawnSpinnerPixels reports whether the leading icon slot of
// container paints a spinner arc.
func usageHasDrawnSpinnerPixels(tt *ui.Tester, container ui.Rect) bool {
	img := tt.Image()
	if img == nil || container.W <= 0 || container.H <= 0 {
		return false
	}
	bounds := img.Bounds()
	x0 := max(bounds.Min.X, int(container.X)+4)
	x1 := min(bounds.Max.X, int(container.X)+26)
	y0 := max(bounds.Min.Y, int(container.Y+container.H/2)-8)
	y1 := min(bounds.Max.Y, int(container.Y+container.H/2)+8)
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	bg := img.RGBAAt(max(bounds.Min.X, int(container.X)+2), max(bounds.Min.Y, int(container.Y)+2))
	diff := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			dr := int(px.R) - int(bg.R)
			dg := int(px.G) - int(bg.G)
			db := int(px.B) - int(bg.B)
			if dr*dr+dg*dg+db*db > 120 {
				diff++
			}
		}
	}
	return diff >= 8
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

func TestUsageRangeSwitchLoadingHasZeroLayoutShift(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 1200, ui.TesterOptions{Now: baseNow})

	app.openSettings(settingsPageUsage)
	tt.Frame()

	if app.usageSummary == nil || app.usageSummary.Totals.Turns <= 0 {
		t.Fatalf("precondition: expected populated sample summary, got %+v", app.usageSummary)
	}

	loadingText := app.msgs().UsageLoading()
	refreshBtn := func() ui.AccessInfo {
		t.Helper()
		acc, ok := tt.AccessByRole(ui.RoleButton, app.msgs().UsageRefreshBtn())
		if !ok || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
			t.Fatalf("missing refresh button; access=%v texts=%v", tt.AccessAll(), tt.Texts())
		}
		return acc
	}
	anchorRect := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("missing anchor %q; texts=%v", name, tt.Texts())
		}
		return r
	}

	btnIdle := refreshBtn()
	rangeIdle := anchorRect(app.msgs().UsageRangeToday())
	kpiIdle := anchorRect(app.msgs().UsageKpiSpend())

	// 1. Refresh above a populated summary: no body loading row, in-place
	// header spinner, and zero spatial shift for the range bar and KPIs.
	app.usageRange = protocol.UsageRange7D
	app.usageLoading = true
	app.usageErr = ""
	app.notifyUsage()
	tt.Frame()

	btnLoading := refreshBtn()
	if btnLoading.Bounds != btnIdle.Bounds {
		t.Fatalf("refresh button bounds shifted during loading: idle=%+v loading=%+v", btnIdle.Bounds, btnLoading.Bounds)
	}
	if btnLoading.Description != loadingText {
		t.Fatalf("expected refresh button loading description %q, got %+v", loadingText, btnLoading)
	}
	if !usageHasDrawnSpinnerPixels(tt, btnLoading.Bounds) {
		t.Fatalf("expected drawn spinner pixels inside btn-usage-refresh")
	}
	if rangeLoading := anchorRect(app.msgs().UsageRangeToday()); rangeLoading != rangeIdle {
		t.Fatalf("time-range selector shifted during loading: idle=%+v loading=%+v", rangeIdle, rangeLoading)
	}
	if kpiLoading := anchorRect(app.msgs().UsageKpiSpend()); kpiLoading != kpiIdle {
		t.Fatalf("KPI row shifted during loading: idle=%+v loading=%+v", kpiIdle, kpiLoading)
	}
	// The old full-width loading row/card is gone: no status-role loading
	// element remains in the page body.
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleStatus && acc.Name == loadingText {
			t.Fatalf("unexpected layout-shifting loading status in page body: %+v", acc)
		}
	}

	// Completion restores the same bounds with no snap.
	app.usageLoading = false
	app.refreshUsageSummaryAsync()
	tt.Frame()
	if btnDone := refreshBtn(); btnDone.Bounds != btnIdle.Bounds {
		t.Fatalf("refresh button shifted after loading: idle=%+v done=%+v", btnIdle.Bounds, btnDone.Bounds)
	}
	if rangeDone := anchorRect(app.msgs().UsageRangeToday()); rangeDone != rangeIdle {
		t.Fatalf("time-range selector shifted after loading: idle=%+v done=%+v", rangeIdle, rangeDone)
	}
	if kpiDone := anchorRect(app.msgs().UsageKpiSpend()); kpiDone != kpiIdle {
		t.Fatalf("KPI row shifted after loading: idle=%+v done=%+v", kpiIdle, kpiDone)
	}

	// 2. Empty summary refreshing: the empty card stays mounted instead of
	// flashing three zeroed KPI cards.
	app.usageSummary = &protocol.UsageSummaryResult{
		Range: protocol.UsageRange30D,
		To:    baseNow,
	}
	app.usageRange = protocol.UsageRange30D
	app.usageLoading = true
	app.usageErr = ""
	app.notifyUsage()
	tt.Frame()
	if !tt.HasText(app.msgs().UsageEmptyTitle()) {
		t.Fatalf("expected empty state card to stay mounted while loading; texts=%v", tt.Texts())
	}
	for _, zeroed := range []string{"$0.00", app.msgs().UsageKpiTurnsCount(0)} {
		if tt.HasText(zeroed) {
			t.Fatalf("zeroed KPI flash %q rendered during empty-summary refresh; texts=%v", zeroed, tt.Texts())
		}
	}

	// 3. Cold initial load keeps a dedicated loading card plus header spinner.
	app.usageSummary = nil
	app.usageLoading = true
	app.usageErr = ""
	app.notifyUsage()
	tt.Frame()
	if !tt.HasText(loadingText) {
		t.Fatalf("expected initial loading card text %q; texts=%v", loadingText, tt.Texts())
	}
	coldBtn := refreshBtn()
	if coldBtn.Description != loadingText {
		t.Fatalf("expected cold-load header spinner description %q, got %+v", loadingText, coldBtn)
	}
	if !usageHasDrawnSpinnerPixels(tt, coldBtn.Bounds) {
		t.Fatalf("expected drawn spinner pixels inside btn-usage-refresh during cold load")
	}
	initialCardFound := false
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleStatus && acc.Name == loadingText && acc.Bounds.W > 100 {
			initialCardFound = true
			break
		}
	}
	if !initialCardFound {
		t.Fatalf("expected dedicated initial loading card during cold load; access=%v", tt.AccessAll())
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

func (app *App) hasActiveUsageTickerForTest() bool {
	app.usageTickMu.Lock()
	defer app.usageTickMu.Unlock()
	return app.usageTickCancel != nil
}

func TestUsageViewAutoRefreshLiveDaemonAndLifecycle(t *testing.T) {
	// 1. Default effective interval matches shared Layer 1 constant (2 minutes),
	// and headless apps without an explicit interval override spawn no background ticker.
	defaultApp := New(Options{Headless: true, InitialLocale: "en-US"})
	defer defaultApp.Close()
	if got := defaultApp.effectiveUsageRefreshInterval(); got != client.UsageAutoRefreshInterval {
		t.Fatalf("effectiveUsageRefreshInterval() = %v, want %v", got, client.UsageAutoRefreshInterval)
	}
	if client.UsageAutoRefreshInterval != 2*time.Minute {
		t.Fatalf("client.UsageAutoRefreshInterval = %v, want 2m", client.UsageAutoRefreshInterval)
	}
	defaultApp.openSettings(settingsPageUsage)
	if defaultApp.hasActiveUsageTickerForTest() {
		t.Fatalf("expected no background usage ticker when Headless=true and UsageAutoRefreshInterval=0")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repoRoot := initUsageTestGitRepo(t)
	homeDir := filepath.Join(t.TempDir(), "daemon-usage-autorefresh-home")

	codexDrv := &usageTestMockDriver{
		kind:         protocol.HarnessCodex,
		defaultModel: "gpt-5.3-codex",
		usage: protocol.TokenUsage{
			InputTokens:  10_000,
			OutputTokens: 2_000,
			CachedTokens: 4_000,
		},
	}

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-usage-auto",
		HostName:       "usage-auto-box",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{codexDrv},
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

	proj, err := pool.OpenProject(ctx, hs.Host.ID, repoRoot, "usage-auto-proj")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	sess, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Auto Refresh Codex Thread",
		Harness:   protocol.HarnessCodex,
		Model:     "gpt-5.3-codex",
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	waitDaemonTurns := func(want int64) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			sum, sumErr := pool.GetUsageSummary(ctx, hs.Host.ID, protocol.UsageSummaryParams{Range: protocol.UsageRange30D})
			if sumErr == nil && sum.Totals.Turns >= want {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for daemon usage turns >= %d", want)
	}

	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "First turn",
	}, "cmsg_auto_1"); err != nil {
		t.Fatalf("StartTurn #1: %v", err)
	}
	waitDaemonTurns(1)

	app := New(Options{
		Headless:                 true,
		InitialLocale:            "en-US",
		Pool:                     pool,
		UsageAutoRefreshInterval: 35 * time.Millisecond,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1200)
	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return app.findThreadByID(sess.ID) != nil
	}, "live session projected into GUI")

	// 1. Open Usage page -> loads initial 1 turn and starts auto-refresh ticker.
	app.openSettings(settingsPageUsage)
	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return !app.usageLoading &&
			!app.usageRefreshInFlight &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 1 &&
			tt.HasText("1 turn")
	}, "initial 1 turn loaded on Usage page")
	if !app.hasActiveUsageTickerForTest() {
		t.Fatalf("expected active usage auto-refresh ticker while Usage page is visible")
	}
	if app.usageLastRefreshedAt.IsZero() {
		t.Fatalf("expected usageLastRefreshedAt to be stamped after initial load")
	}

	// 2. Complete a 2nd turn on the daemon WITHOUT closing/reopening Usage or clicking Refresh.
	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "Second turn",
	}, "cmsg_auto_2"); err != nil {
		t.Fatalf("StartTurn #2: %v", err)
	}
	waitDaemonTurns(2)

	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return !app.usageLoading &&
			!app.usageRefreshInFlight &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 2 &&
			tt.HasText("2 turns")
	}, "automatic periodic tick updated Usage page to 2 turns")
	if app.usageErr != "" {
		t.Fatalf("unexpected usageErr after automatic tick: %q", app.usageErr)
	}

	// 3. Switch away from Usage page -> ticker stops and no further refreshes run.
	app.selectSettingsPage(settingsPageGeneral)
	tt.Frame()
	if app.hasActiveUsageTickerForTest() {
		t.Fatalf("expected usage auto-refresh ticker to stop after switching to General page")
	}
	usageTestWaitFor(t, tt, 2*time.Second, func() bool {
		return !app.usageRefreshInFlight && !app.usageLoading
	}, "any in-flight usage request settled after leaving Usage page")
	seqAfterLeave := app.usageReqSeq
	for range 5 {
		time.Sleep(30 * time.Millisecond)
		tt.Frame()
	}
	if app.usageReqSeq != seqAfterLeave {
		t.Fatalf("usageReqSeq advanced after leaving Usage page: before=%d after=%d", seqAfterLeave, app.usageReqSeq)
	}

	// Record a 3rd turn while away so reopening Usage verifies immediate refresh.
	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "Third turn while away",
	}, "cmsg_auto_3"); err != nil {
		t.Fatalf("StartTurn #3: %v", err)
	}
	waitDaemonTurns(3)

	// 4. Reopen Usage page -> immediate refresh picks up 3 turns and ticker resumes.
	app.selectSettingsPage(settingsPageUsage)
	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return !app.usageLoading &&
			!app.usageRefreshInFlight &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 3 &&
			tt.HasText("3 turns")
	}, "immediate refresh on reopening Usage page")
	if !app.hasActiveUsageTickerForTest() {
		t.Fatalf("expected usage auto-refresh ticker to resume after reopening Usage page")
	}

	// Complete a 4th turn to confirm resumed ticker continues updating reactively.
	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "Fourth turn after resume",
	}, "cmsg_auto_4"); err != nil {
		t.Fatalf("StartTurn #4: %v", err)
	}
	waitDaemonTurns(4)

	usageTestWaitFor(t, tt, 5*time.Second, func() bool {
		return !app.usageLoading &&
			!app.usageRefreshInFlight &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 4 &&
			tt.HasText("4 turns")
	}, "resumed periodic ticker updated Usage page to 4 turns")

	// Closing Settings also stops the ticker cleanly.
	app.closeSettings()
	tt.Frame()
	if app.hasActiveUsageTickerForTest() {
		t.Fatalf("expected usage auto-refresh ticker to stop after closeSettings()")
	}
	usageTestWaitFor(t, tt, 2*time.Second, func() bool {
		return !app.usageRefreshInFlight && !app.usageLoading
	}, "in-flight usage request settled after closeSettings")
	seqAfterClose := app.usageReqSeq
	for range 5 {
		time.Sleep(30 * time.Millisecond)
		tt.Frame()
	}
	if app.usageReqSeq != seqAfterClose {
		t.Fatalf("usageReqSeq advanced after closeSettings(): before=%d after=%d", seqAfterClose, app.usageReqSeq)
	}
	if app.usageErr != "" {
		t.Fatalf("unexpected usageErr = %q", app.usageErr)
	}
	assertUsageReactiveHygieneClean(t, tt)
}

type usageAutoRefreshMockServer struct {
	mu         sync.Mutex
	hostID     string
	hostName   string
	usage      protocol.UsageSummaryResult
	usageErr   *protocol.RPCError
	usageCalls []protocol.UsageSummaryParams
	usageGate  chan struct{}
	seq        atomic.Uint64
}

func newUsageAutoRefreshMockServer() *usageAutoRefreshMockServer {
	s := &usageAutoRefreshMockServer{
		hostID:   "host-usage-mock",
		hostName: "usage-mock-box",
	}
	s.seq.Store(1)
	return s
}

func (m *usageAutoRefreshMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *usageAutoRefreshMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &railPipeStream{r: bufio.NewReader(s2cR), rc: s2cR, w: c2sW}
	srv := &railPipeStream{r: bufio.NewReader(c2sR), rc: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *usageAutoRefreshMockServer) recordedUsageCalls() []protocol.UsageSummaryParams {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]protocol.UsageSummaryParams(nil), m.usageCalls...)
}

func (m *usageAutoRefreshMockServer) setUsageSummary(u protocol.UsageSummaryResult, rpcErr *protocol.RPCError) {
	m.mu.Lock()
	m.usage = u
	m.usageErr = rpcErr
	m.mu.Unlock()
}

func (m *usageAutoRefreshMockServer) serve(st *railPipeStream) {
	defer st.Close()
	sendOK := func(reqID json.RawMessage, res any) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"result":  res,
		})
		_ = st.WriteFrame(context.Background(), resp)
	}
	sendErr := func(reqID json.RawMessage, rpcErr *protocol.RPCError) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"error":   rpcErr,
		})
		_ = st.WriteFrame(context.Background(), resp)
	}
	for {
		raw, err := st.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		reqID := append(json.RawMessage(nil), req.ID...)
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(reqID, protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-usage-mock",
				HostID:        m.hostID,
				HostName:      m.hostName,
				CurrentSeq:    m.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: m.seq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(reqID, []protocol.Project{})
		case protocol.MethodSessionList:
			sendOK(reqID, []protocol.Session{})
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		case protocol.MethodPeerList:
			sendOK(reqID, protocol.PeerListResult{})
		case protocol.MethodPeerPolicyGet:
			sendOK(reqID, protocol.DefaultPeerPolicy())
		case protocol.MethodUsageSummary:
			var params protocol.UsageSummaryParams
			_ = json.Unmarshal(req.Params, &params)
			m.mu.Lock()
			m.usageCalls = append(m.usageCalls, params)
			gate := m.usageGate
			u := m.usage
			rpcErr := m.usageErr
			m.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if rpcErr != nil {
				sendErr(reqID, rpcErr)
			} else {
				sendOK(reqID, u)
			}
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

func makeMockUsageSummary(now time.Time, turns int64) protocol.UsageSummaryResult {
	from := now.AddDate(0, 0, -29)
	return protocol.UsageSummaryResult{
		Range:         protocol.UsageRange30D,
		From:          &from,
		To:            now,
		PricingSource: protocol.UsagePricingSourceBuiltin,
		Totals: protocol.UsageTotals{
			Sessions:     1,
			Turns:        turns,
			InputTokens:  turns * 5_000,
			OutputTokens: turns * 1_000,
			TotalTokens:  turns * 6_000,
			CostUSD:      float64(turns) * 0.10,
		},
		ByModel: []protocol.UsageModelBreakdown{
			{
				Model:        "gpt-5.3-codex",
				DisplayName:  "GPT-5.3 Codex",
				Harness:      protocol.HarnessCodex,
				Turns:        turns,
				Sessions:     1,
				InputTokens:  turns * 5_000,
				OutputTokens: turns * 1_000,
				TotalTokens:  turns * 6_000,
				TokenShare:   1.0,
				CostUSD:      float64(turns) * 0.10,
				CostShare:    1.0,
				CostSource:   protocol.UsageCostSourceEstimated,
				LastUsedAt:   now,
			},
		},
	}
}

func TestUsageAutoRefreshRPCParamsFocusAndHostLive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	baseNow := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	srv := newUsageAutoRefreshMockServer()
	srv.setUsageSummary(makeMockUsageSummary(baseNow, 1), nil)

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      srv.hostID,
		Name:    srv.hostName,
		Mode:    protocol.TransportLocal,
		Address: "mock://usage-box",
	}, "usage-token"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Part A: Periodic ticker sends RefreshPricing=false, does not flash error on silent tick failure,
	// and stops sending RPCs completely once the user leaves the Usage page.
	app := New(Options{
		Headless:                 true,
		InitialLocale:            "en-US",
		Pool:                     pool,
		UsageAutoRefreshInterval: 35 * time.Millisecond,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1100)
	tt.Frame()

	app.openSettings(settingsPageUsage)
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return !app.usageLoading && !app.usageRefreshInFlight && app.usageSummary != nil && app.usageSummary.Totals.Turns == 1
	}, "initial mock usage load")

	// Update server to 2 turns and wait for silent periodic tick.
	srv.setUsageSummary(makeMockUsageSummary(baseNow.Add(time.Minute), 2), nil)
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return app.usageSummary != nil && app.usageSummary.Totals.Turns == 2 && !app.usageRefreshInFlight
	}, "silent periodic tick updated turns to 2")

	// All automatic calls so far must have RefreshPricing == false.
	calls := srv.recordedUsageCalls()
	if len(calls) < 2 {
		t.Fatalf("expected at least 2 usage.summary calls, got %d", len(calls))
	}
	for i, p := range calls {
		if p.RefreshPricing {
			t.Fatalf("call[%d] had RefreshPricing=true on automatic load/tick, want false", i)
		}
	}

	// Transient RPC failure during a silent periodic tick keeps existing summary intact with no error banner.
	callsBeforeErr := len(calls)
	srv.setUsageSummary(protocol.UsageSummaryResult{}, protocol.NewRPCError(-32603, protocol.ErrInternal, "transient backend hiccup", nil))
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return len(srv.recordedUsageCalls()) > callsBeforeErr && !app.usageRefreshInFlight
	}, "silent periodic tick observed transient RPC error")
	if app.usageErr != "" {
		t.Fatalf("silent tick error should not flash usageErr banner when summary exists, got %q", app.usageErr)
	}
	if app.usageSummary == nil || app.usageSummary.Totals.Turns != 2 {
		t.Fatalf("silent tick error should preserve existing summary (turns=2), got %+v", app.usageSummary)
	}

	// Clicking Refresh sends RefreshPricing=true and recovers cleanly.
	srv.setUsageSummary(makeMockUsageSummary(baseNow.Add(2*time.Minute), 3), nil)
	callsBeforeManual := len(srv.recordedUsageCalls())
	usageTestClickRole(t, tt, ui.RoleButton, "Refresh")
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return !app.usageLoading && !app.usageRefreshInFlight && app.usageSummary != nil && app.usageSummary.Totals.Turns == 3
	}, "manual Refresh button reload")
	callsAfterManual := srv.recordedUsageCalls()
	sawPricingRefresh := false
	for _, p := range callsAfterManual[callsBeforeManual:] {
		if p.RefreshPricing {
			sawPricingRefresh = true
			break
		}
	}
	if !sawPricingRefresh {
		t.Fatalf("expected manual Refresh click to send RefreshPricing=true; calls=%+v", callsAfterManual[callsBeforeManual:])
	}

	// Leaving Usage stops ticker: zero further usage.summary RPC calls arrive at server.
	app.selectSettingsPage(settingsPageGeneral)
	tt.Frame()
	usageTestWaitFor(t, tt, 2*time.Second, func() bool {
		return !app.usageRefreshInFlight && !app.usageLoading
	}, "in-flight settled after leaving Usage")
	callsAfterLeave := len(srv.recordedUsageCalls())
	for range 5 {
		time.Sleep(30 * time.Millisecond)
		tt.Frame()
	}
	if got := len(srv.recordedUsageCalls()); got != callsAfterLeave {
		t.Fatalf("expected zero usage.summary calls after leaving Usage page: before=%d after=%d", callsAfterLeave, got)
	}
	assertUsageReactiveHygieneClean(t, tt)

	// Part B: Window refocus stale refresh (SetHeadlessWindowBlurredForTest) and host becoming live.
	srv.setUsageSummary(makeMockUsageSummary(baseNow, 1), nil)
	focusApp := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer focusApp.Close()

	ftt := ui.NewTesterWith(focusApp.View, 1380, 1100, ui.TesterOptions{Now: baseNow})
	ftt.Frame()

	focusApp.openSettings(settingsPageUsage)
	usageTestWaitFor(t, ftt, 3*time.Second, func() bool {
		return !focusApp.usageLoading && !focusApp.usageRefreshInFlight && focusApp.usageSummary != nil && focusApp.usageSummary.Totals.Turns == 1
	}, "initial load on focusApp")

	// Refocusing BEFORE the 2-minute interval elapses must NOT fire an unnecessary RPC.
	callsBeforeFreshFocus := len(srv.recordedUsageCalls())
	srv.setUsageSummary(makeMockUsageSummary(baseNow.Add(30*time.Second), 5), nil)
	focusApp.SetHeadlessWindowBlurredForTest(true)
	ftt.Advance(30 * time.Second)
	focusApp.SetHeadlessWindowBlurredForTest(false)
	ftt.Frame()
	time.Sleep(50 * time.Millisecond)
	ftt.Frame()
	if got := len(srv.recordedUsageCalls()); got != callsBeforeFreshFocus {
		t.Fatalf("refocus before interval elapsed should not trigger refresh: before=%d after=%d", callsBeforeFreshFocus, got)
	}

	// Refocusing AFTER >= 2 minutes elapsed triggers a silent refresh (RefreshPricing=false).
	callsBeforeStaleFocus := len(srv.recordedUsageCalls())
	focusApp.SetHeadlessWindowBlurredForTest(true)
	ftt.Advance(client.UsageAutoRefreshInterval)
	focusApp.SetHeadlessWindowBlurredForTest(false)
	usageTestWaitFor(t, ftt, 3*time.Second, func() bool {
		return !focusApp.usageRefreshInFlight && focusApp.usageSummary != nil && focusApp.usageSummary.Totals.Turns == 5
	}, "stale window refocus triggered silent usage refresh")
	for _, p := range srv.recordedUsageCalls()[callsBeforeStaleFocus:] {
		if p.RefreshPricing {
			t.Fatalf("stale refocus refresh should use RefreshPricing=false")
		}
	}

	// Host transition from non-live -> PhaseLive while Usage page is visible triggers silent refresh.
	callsBeforeHostLive := len(srv.recordedUsageCalls())
	srv.setUsageSummary(makeMockUsageSummary(baseNow.Add(5*time.Minute), 9), nil)
	focusApp.hosts = []client.HostState{
		{
			Host:  protocol.HostInfo{ID: srv.hostID, Name: srv.hostName, Mode: protocol.TransportLocal},
			Phase: client.PhaseConnectingLocal,
		},
	}
	focusApp.SyncFromPool()
	usageTestWaitFor(t, ftt, 3*time.Second, func() bool {
		return !focusApp.usageRefreshInFlight && focusApp.usageSummary != nil && focusApp.usageSummary.Totals.Turns == 9
	}, "host transitioning to PhaseLive triggered silent usage refresh")
	if len(srv.recordedUsageCalls()) <= callsBeforeHostLive {
		t.Fatalf("expected usage.summary RPC when host transitioned to PhaseLive")
	}
	for _, p := range srv.recordedUsageCalls()[callsBeforeHostLive:] {
		if p.RefreshPricing {
			t.Fatalf("newly-live host refresh should use RefreshPricing=false")
		}
	}
	assertUsageReactiveHygieneClean(t, ftt)
}

func TestUsagePendingOutcomeSequenceGuard(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	newer := makeMockUsageSummary(now, 7)
	older := makeMockUsageSummary(now, 1)

	// 1. Newer outcome (seq=2) is queued first; slower older outcome (seq=1) must NOT overwrite it.
	app.usageReqSeq = 2
	app.usageLoading = true
	app.usageRefreshInFlight = true
	app.storePendingUsageOutcome(&pendingUsageOutcome{seq: 2, summary: &newer, silent: false})
	app.storePendingUsageOutcome(&pendingUsageOutcome{seq: 1, summary: &older, silent: false})

	app.usageMu.Lock()
	queued := app.pendingUsage
	app.usageMu.Unlock()
	if queued == nil || queued.seq != 2 {
		t.Fatalf("pendingUsage overwritten by older outcome: got %+v, want seq=2", queued)
	}

	app.drainPendingUsageResult()
	if app.usageLoading || app.usageRefreshInFlight {
		t.Fatalf("expected loading/inFlight cleared after draining seq=2; loading=%v inFlight=%v", app.usageLoading, app.usageRefreshInFlight)
	}
	if app.usageSummary == nil || app.usageSummary.Totals.Turns != 7 {
		t.Fatalf("usageSummary turns = %+v, want 7", app.usageSummary)
	}
	if app.usageLastRefreshedAt.IsZero() {
		t.Fatalf("expected usageLastRefreshedAt updated after successful drain")
	}

	// 2. Stale outcome (seq=2) arriving while seq=3 is active must be ignored without clearing in-flight state.
	app.usageReqSeq = 3
	app.usageLoading = true
	app.usageRefreshInFlight = true
	app.storePendingUsageOutcome(&pendingUsageOutcome{seq: 2, summary: &older, silent: false})
	app.drainPendingUsageResult()
	if !app.usageLoading || !app.usageRefreshInFlight {
		t.Fatalf("stale seq=2 outcome prematurely cleared loading/inFlight for seq=3")
	}
	if app.usageSummary.Totals.Turns != 7 {
		t.Fatalf("stale seq=2 outcome clobbered usageSummary turns=%d, want 7", app.usageSummary.Totals.Turns)
	}

	// 3. Silent error while summary exists clears loading/inFlight without setting usageErr.
	app.storePendingUsageOutcome(&pendingUsageOutcome{seq: 3, errText: "temporary timeout", silent: true})
	app.drainPendingUsageResult()
	if app.usageLoading || app.usageRefreshInFlight {
		t.Fatalf("expected loading/inFlight cleared after silent error drain")
	}
	if app.usageErr != "" {
		t.Fatalf("silent error should not populate usageErr when summary exists, got %q", app.usageErr)
	}

	// 4. Non-silent error sets usageErr even when summary exists.
	app.usageReqSeq = 4
	app.usageLoading = true
	app.usageRefreshInFlight = true
	app.storePendingUsageOutcome(&pendingUsageOutcome{seq: 4, errText: "rpc failed", silent: false})
	app.drainPendingUsageResult()
	if app.usageErr != "rpc failed" {
		t.Fatalf("non-silent error usageErr = %q, want %q", app.usageErr, "rpc failed")
	}

	// 5. Silent error when summary is nil DOES surface usageErr.
	app.usageSummary = nil
	app.usageErr = ""
	app.usageReqSeq = 5
	app.usageLoading = true
	app.usageRefreshInFlight = true
	app.storePendingUsageOutcome(&pendingUsageOutcome{seq: 5, errText: "offline", silent: true})
	app.drainPendingUsageResult()
	if app.usageErr != "offline" {
		t.Fatalf("silent error with nil summary usageErr = %q, want %q", app.usageErr, "offline")
	}
}

func TestUsageQuotasSectionEmptyTurnsFiltersResetPendingAndStates(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 1200, ui.TesterOptions{Now: baseNow})

	app.openSettings(settingsPageUsage)
	// Force empty local usage turns (Turns == 0) to verify the Usage page shows the
	// compact "Quotas" trigger button and does NOT render inline quotas or probe early.
	app.usageSummary = &protocol.UsageSummaryResult{
		Range: protocol.UsageRange30D,
		To:    baseNow,
	}
	app.usageLoading = false
	app.notifyUsage()
	tt.Frame()

	if app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected quotas drawer closed when opening Usage page")
	}
	if app.usageQuotas != nil {
		t.Fatalf("expected usageQuotas to stay nil before opening drawer (on-demand), got %+v", app.usageQuotas)
	}
	if !tt.HasText("Quotas") || !tt.HasText("No local usage recorded yet") {
		t.Fatalf("expected Quotas trigger and empty local usage card; texts=%v", tt.Texts())
	}
	if tt.HasText("Subscription Quotas") || tt.HasText("82%") {
		t.Fatalf("Usage page must NOT render inline quota ledger before opening drawer; texts=%v", tt.Texts())
	}

	// Verify "Quotas" trigger button matches "Refresh" button height and sits to its left.
	quotasBtn, okQB := tt.AccessByRole(ui.RoleButton, "Quotas")
	refreshBtn, okRB := tt.AccessByRole(ui.RoleButton, "Refresh")
	if !okQB || !okRB {
		t.Fatalf("expected both Quotas and Refresh buttons in Usage header; access=%+v", tt.AccessAll())
	}
	if quotasBtn.Bounds.H != refreshBtn.Bounds.H {
		t.Fatalf("Quotas button height (%.1f) should match Refresh button height (%.1f)", quotasBtn.Bounds.H, refreshBtn.Bounds.H)
	}
	if quotasBtn.Bounds.X >= refreshBtn.Bounds.X {
		t.Fatalf("Quotas button (X=%.1f) should sit to the left of Refresh (X=%.1f)", quotasBtn.Bounds.X, refreshBtn.Bounds.X)
	}

	// Clicking "Quotas" opens the right-side slide-over drawer and loads sample quotas on demand.
	usageTestClickRole(t, tt, ui.RoleButton, "Quotas")
	tt.Frame()
	if !app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected quotas drawer open after clicking Quotas button")
	}

	// Drawer dialog must align flush to the right edge at 500px wide and full window height.
	drawerAcc, okDrawer := tt.AccessByRole(ui.RoleDialog, "Subscription Quotas")
	if !okDrawer {
		t.Fatalf("missing RoleDialog 'Subscription Quotas'; access=%+v", tt.AccessAll())
	}
	if drawerAcc.Bounds.W != 500 || drawerAcc.Bounds.H != 1200 || drawerAcc.Bounds.Y != 0 || drawerAcc.Bounds.X+drawerAcc.Bounds.W != 1380 {
		t.Fatalf("expected 500x1200 right-edge slide-over drawer at X=880, got %+v", drawerAcc.Bounds)
	}

	for _, want := range []string{
		"Subscription Quotas",
		"Uses local harness logins · No sign-in in Skein",
		"Codex",
		"Plus",
		"82%",
		"64%",
		"left",
		"Credits: 120 credits",
		"2 reset credits",
		"Antigravity",
		"Gemini Models",
		"Claude & GPT Models",
		"OMP · Anthropic",
		"Droid",
		"Standard",
		"Droid Core",
		"Monthly",
		"92%",
		"84%",
		"95%",
		"100%",
		"98%",
		"CLI quota queries unavailable for OpenCode.",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q inside Quotas drawer; texts=%v", want, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "82% left"); !ok {
		t.Fatalf("expected accessible RoleGroup '82%% left' for two-tone percentage; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "64% left"); !ok {
		t.Fatalf("expected accessible RoleGroup '64%% left' for two-tone percentage; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "92% left"); !ok {
		t.Fatalf("expected accessible RoleGroup '92%% left' for sample Droid window; access=%+v", tt.AccessAll())
	}
	if tt.HasText("Filtered:") {
		t.Fatalf("filter strip must stay hidden when no harness/host filter is active; texts=%v", tt.Texts())
	}

	// Pressing Esc closes ONLY the Quotas drawer and keeps Settings -> Usage open.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected Esc to close Quotas drawer; settingsOpen=%v page=%q texts=%v access=%+v", app.settingsOpen, app.settingsPage, tt.Texts(), tt.AccessAll())
	}
	if !app.settingsOpen || app.settingsPage != settingsPageUsage {
		t.Fatalf("Esc while Quotas drawer is open must keep Settings -> Usage open; open=%v page=%q", app.settingsOpen, app.settingsPage)
	}

	// Filtering by Droid on Usage page and opening Quotas surfaces the filter context strip
	// ("Filtered: Droid" + "Show all") and Droid's grouped Standard + Droid Core quota windows.
	usageTestClickRole(t, tt, ui.RoleRadio, "Droid")
	tt.Frame()
	usageTestClickRole(t, tt, ui.RoleButton, "Quotas")
	tt.Frame()
	if !tt.HasText("Filtered: Droid") || !tt.HasText("Show all") {
		t.Fatalf("expected active filter strip inside drawer for Droid; texts=%v", tt.Texts())
	}
	for _, want := range []string{"Standard", "Droid Core", "Monthly", "92%", "84%", "95%", "100%", "98%"} {
		if !tt.HasText(want) {
			t.Fatalf("Droid filter should render sample Droid quota window %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("CLI quota queries unavailable for") || tt.HasText("82%") {
		t.Fatalf("Droid filter should hide footnote and Codex quota card; texts=%v", tt.Texts())
	}

	// Clicking "Show all" in the filter context strip clears the filter in place.
	usageTestClickRole(t, tt, ui.RoleButton, "Show all")
	tt.Frame()
	if app.usageHarnessFilter != "" || app.usageHostFilter != "" {
		t.Fatalf("expected Show all to clear filters, got harness=%q host=%q", app.usageHarnessFilter, app.usageHostFilter)
	}
	if tt.HasText("Filtered:") || !tt.HasText("82%") {
		t.Fatalf("expected Show all to hide filter strip and restore full quota ledger; texts=%v", tt.Texts())
	}

	// Close drawer, filter by OpenCode, reopen drawer -> verifies OpenCode notice card.
	usageTestClickRole(t, tt, ui.RoleButton, "Close")
	tt.Frame()
	if app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected Close button to close Quotas drawer")
	}
	usageTestClickRole(t, tt, ui.RoleRadio, "OpenCode")
	tt.Frame()
	usageTestClickRole(t, tt, ui.RoleButton, "Quotas")
	tt.Frame()
	if !tt.HasText("Filtered: OpenCode") || !tt.HasText("OpenCode CLI does not expose a headless quota command") || !tt.HasText("Web Console") {
		t.Fatalf("OpenCode filter should render filter strip and explicit unsupported explanation; texts=%v", tt.Texts())
	}

	// Switch to zh-CN while filter is active -> verify localized filter strip & show all button.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	if !tt.HasText("当前筛选：OpenCode") || !tt.HasText("查看全部") {
		t.Fatalf("expected zh-CN filter strip '当前筛选：OpenCode' and '查看全部'; texts=%v", tt.Texts())
	}

	// Clear filter back to All and verify zh-CN bilingual rendering inside drawer.
	usageTestClickRole(t, tt, ui.RoleButton, "查看全部")
	tt.Frame()
	for _, want := range []string{
		"订阅剩余额度",
		"复用本机引擎登录态查询 · 无需在 Skein 登录",
		"剩余",
		"82%",
		"5 小时",
		"7 天",
		"每周",
		"每月",
		"后重置",
		"Gemini 模型",
		"Claude 与 GPT 模型",
		"标准模型",
		"Droid Core",
		"92%",
		"84%",
		"95%",
		"100%",
		"98%",
		"OpenCode 暂不支持本机 CLI 额度查询。",
	} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN quotas drawer missing %q; texts=%v", want, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "82% 剩余"); !ok {
		t.Fatalf("expected accessible RoleGroup '82%% 剩余' in zh-CN; access=%+v", tt.AccessAll())
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "92% 剩余"); !ok {
		t.Fatalf("expected accessible RoleGroup '92%% 剩余' for sample Droid window in zh-CN; access=%+v", tt.AccessAll())
	}

	// Verify reset_pending (both explicit NotReadSince and elapsed ResetsAt) NEVER fabricates 100% left,
	// alongside compact auth rail (with copy chip + toast), stale Cached·age + ReadError warning,
	// unlimited window, and multi-host badge.
	fetchedPast := baseNow.Add(-2 * time.Hour)
	elapsedReset := baseNow.Add(-15 * time.Minute)
	futureReset := baseNow.Add(3*time.Hour + 10*time.Minute)
	app.localeOverride = "en-US"
	app.hosts = []client.HostState{
		{Host: protocol.HostInfo{ID: "host-a", Name: "Workstation", Connected: true}},
		{Host: protocol.HostInfo{ID: "host-b", Name: "BuildBox", Connected: true}},
	}
	app.usageQuotas = &protocol.UsageQuotasResult{
		GeneratedAt: baseNow,
		Entries: []protocol.UsageQuotaEntry{
			{
				ID:          "q-reset-pending",
				HostID:      "host-a",
				HostName:    "Workstation",
				Harness:     protocol.HarnessCodex,
				DisplayName: "Codex",
				Brand:       protocol.BrandCodex,
				Status:      protocol.QuotaStatusStale,
				Stale:       true,
				ReadError:   "probe timed out",
				FetchedAt:   &fetchedPast,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "explicit-pending",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						RemainingPercent: 100,
						HasPercent:       true,
						NotReadSince:     &elapsedReset,
						Status:           protocol.QuotaWindowResetPending,
					},
					{
						ID:               "elapsed-reset",
						Label:            "7d",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						RemainingPercent: 100,
						HasPercent:       true,
						ResetsAt:         &elapsedReset,
						Status:           protocol.QuotaWindowOK,
					},
				},
			},
			{
				ID:          "q-auth",
				HostID:      "host-b",
				HostName:    "BuildBox",
				Harness:     protocol.HarnessAntigravity,
				DisplayName: "Antigravity",
				Brand:       protocol.BrandAntigravity,
				Status:      protocol.QuotaStatusAuthRequired,
				Windows:     []protocol.UsageQuotaWindow{},
			},
			{
				ID:          "q-auth-droid",
				HostID:      "host-b",
				HostName:    "BuildBox",
				Harness:     protocol.HarnessDroid,
				DisplayName: "Droid",
				Brand:       protocol.BrandDroid,
				Status:      protocol.QuotaStatusAuthRequired,
				Windows:     []protocol.UsageQuotaWindow{},
			},
			{
				ID:               "q-unlimited",
				HostID:           "host-a",
				HostName:         "Workstation",
				Harness:          protocol.HarnessOMP,
				DisplayName:      "OMP · Enterprise",
				Brand:            protocol.BrandAnthropic,
				Status:           protocol.QuotaStatusReady,
				FetchedAt:        &baseNow,
				CreditsUnlimited: true,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:         "spend",
						Label:      "Spending limit",
						WindowKind: protocol.QuotaWindowKindSpend,
						Unlimited:  true,
						ResetsAt:   &futureReset,
						Status:     protocol.QuotaWindowOK,
					},
				},
			},
		},
	}
	app.notifyAll()
	tt.Frame()

	for _, want := range []string{
		"Reset passed · refresh",
		"Cached · 2h ago",
		"probe timed out",
		"Not signed in",
		"agy login",
		"droid",
		"Unlimited",
		"Unlimited credits",
		"Workstation",
		"BuildBox",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected state token %q in quotas drawer; texts=%v", want, tt.Texts())
		}
	}
	if got := quotaAuthLoginCommand(protocol.HarnessDroid); got != "droid" {
		t.Fatalf("quotaAuthLoginCommand(HarnessDroid) = %q, want %q", got, "droid")
	}
	if tt.HasText("100% left") || tt.HasText("100%") {
		t.Fatalf("reset_pending window must NEVER fabricate '100%%'; texts=%v", tt.Texts())
	}
	if tt.HasText("Sign in via terminal:") {
		t.Fatalf("compact auth rail should not show verbose legacy login sentence; texts=%v", tt.Texts())
	}

	// Clicking the compact rail command copy chips copies each login command and raises a success toast above the drawer.
	usageTestClickRole(t, tt, ui.RoleButton, "Copy agy login")
	tt.Frame()
	if got := app.readClipboardText(); got != "agy login" {
		t.Fatalf("clipboard after clicking auth copy chip = %q, want %q", got, "agy login")
	}
	if !tt.HasText("Copied agy login") {
		t.Fatalf("expected toast 'Copied agy login' floating above drawer; texts=%v", tt.Texts())
	}
	usageTestClickRole(t, tt, ui.RoleButton, "Copy droid")
	tt.Frame()
	if got := app.readClipboardText(); got != "droid" {
		t.Fatalf("clipboard after clicking Droid auth copy chip = %q, want %q", got, "droid")
	}
	if !tt.HasText("Copied droid") {
		t.Fatalf("expected toast 'Copied droid' floating above drawer; texts=%v", tt.Texts())
	}

	// Navigating to another Settings page closes the drawer cleanly.
	app.selectSettingsPage(settingsPageGeneral)
	tt.Frame()
	if app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected selectSettingsPage(General) to close Quotas drawer")
	}

	// Reopening Usage, opening drawer, pressing Esc twice: first closes drawer, second closes Settings.
	// Reopening Usage, opening drawer, clicking backdrop closes ONLY drawer, then reopen and verify double-Esc.
	app.selectSettingsPage(settingsPageUsage)
	tt.Frame()
	usageTestClickRole(t, tt, ui.RoleButton, "Quotas")
	tt.Frame()
	if !app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected Quotas drawer open before backdrop click check")
	}
	tt.ClickAt(ui.Point{X: 200, Y: 600})
	tt.Frame()
	if app.IsUsageQuotasDrawerOpen() || !app.settingsOpen || app.settingsPage != settingsPageUsage {
		t.Fatalf("backdrop click should close only drawer: drawer=%v settingsOpen=%v page=%q", app.IsUsageQuotasDrawerOpen(), app.settingsOpen, app.settingsPage)
	}
	usageTestClickRole(t, tt, ui.RoleButton, "Quotas")
	tt.Frame()
	if !app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected Quotas drawer open before double-Esc check")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsUsageQuotasDrawerOpen() || !app.settingsOpen || app.settingsPage != settingsPageUsage {
		t.Fatalf("first Esc should close only drawer: drawer=%v settingsOpen=%v page=%q", app.IsUsageQuotasDrawerOpen(), app.settingsOpen, app.settingsPage)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.settingsOpen {
		t.Fatalf("second Esc should close Settings")
	}

	assertUsageReactiveHygieneClean(t, tt)
}

type usageQuotasLiveMockServer struct {
	mu           sync.Mutex
	hostID       string
	hostName     string
	summary      protocol.UsageSummaryResult
	quotas       protocol.UsageQuotasResult
	quotasErr    *protocol.RPCError
	summaryCalls []protocol.UsageSummaryParams
	quotasCalls  []protocol.UsageQuotasParams
	quotasGate   chan struct{}
	pushCh       chan protocol.UsageQuotasUpdatedPayload
	seq          atomic.Uint64
}

func newUsageQuotasLiveMockServer() *usageQuotasLiveMockServer {
	s := &usageQuotasLiveMockServer{
		hostID:   "host-quotas-live",
		hostName: "quotas-box",
		pushCh:   make(chan protocol.UsageQuotasUpdatedPayload, 8),
	}
	s.seq.Store(1)
	return s
}

func (m *usageQuotasLiveMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *usageQuotasLiveMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &railPipeStream{r: bufio.NewReader(s2cR), rc: s2cR, w: c2sW}
	srv := &railPipeStream{r: bufio.NewReader(c2sR), rc: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *usageQuotasLiveMockServer) recordedQuotasCalls() []protocol.UsageQuotasParams {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]protocol.UsageQuotasParams(nil), m.quotasCalls...)
}

func (m *usageQuotasLiveMockServer) recordedSummaryCalls() []protocol.UsageSummaryParams {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]protocol.UsageSummaryParams(nil), m.summaryCalls...)
}

func (m *usageQuotasLiveMockServer) serve(st *railPipeStream) {
	defer st.Close()
	var writeMu sync.Mutex
	writeFrame := func(payload []byte) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = st.WriteFrame(context.Background(), payload)
	}
	sendOK := func(reqID json.RawMessage, res any) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"result":  res,
		})
		writeFrame(resp)
	}
	sendErr := func(reqID json.RawMessage, rpcErr *protocol.RPCError) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"error":   rpcErr,
		})
		writeFrame(resp)
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case payload := <-m.pushCh:
				notif, err := protocol.NewNotification(protocol.NotifyUsageQuotasUpdated, payload)
				if err != nil {
					continue
				}
				raw, err := json.Marshal(notif)
				if err != nil {
					continue
				}
				writeFrame(raw)
			}
		}
	}()

	for {
		raw, err := st.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		reqID := append(json.RawMessage(nil), req.ID...)
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(reqID, protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-quotas-mock",
				HostID:        m.hostID,
				HostName:      m.hostName,
				CurrentSeq:    m.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: m.seq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(reqID, []protocol.Project{})
		case protocol.MethodSessionList:
			sendOK(reqID, []protocol.Session{})
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		case protocol.MethodPeerList:
			sendOK(reqID, protocol.PeerListResult{})
		case protocol.MethodPeerPolicyGet:
			sendOK(reqID, protocol.DefaultPeerPolicy())
		case protocol.MethodUsageSummary:
			var params protocol.UsageSummaryParams
			_ = json.Unmarshal(req.Params, &params)
			m.mu.Lock()
			m.summaryCalls = append(m.summaryCalls, params)
			u := m.summary
			m.mu.Unlock()
			sendOK(reqID, u)
		case protocol.MethodUsageQuotas:
			var params protocol.UsageQuotasParams
			_ = json.Unmarshal(req.Params, &params)
			m.mu.Lock()
			m.quotasCalls = append(m.quotasCalls, params)
			gate := m.quotasGate
			q := m.quotas
			rpcErr := m.quotasErr
			m.mu.Unlock()
			go func() {
				if gate != nil {
					<-gate
				}
				if rpcErr != nil {
					sendErr(reqID, rpcErr)
				} else {
					sendOK(reqID, q)
				}
			}()
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

func TestUsageQuotasLivePushIndependentLoadAndForceRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	baseNow := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)
	resets5h := baseNow.Add(3 * time.Hour)
	srv := newUsageQuotasLiveMockServer()
	srv.summary = makeMockUsageSummary(baseNow, 2)
	srv.quotasGate = make(chan struct{})
	srv.quotas = protocol.UsageQuotasResult{
		HostID:      srv.hostID,
		GeneratedAt: baseNow,
		Entries: []protocol.UsageQuotaEntry{
			{
				ID:           "live-codex",
				Harness:      protocol.HarnessCodex,
				DisplayName:  "Codex",
				Brand:        protocol.BrandCodex,
				Plan:         "Plus",
				AccountLabel: "a***@example.com",
				Status:       protocol.QuotaStatusReady,
				Source:       protocol.QuotaSourceCodexRPC,
				FetchedAt:    &baseNow,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "primary",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						UsedPercent:      18,
						RemainingPercent: 82,
						HasPercent:       true,
						ResetsAt:         &resets5h,
						Status:           protocol.QuotaWindowOK,
					},
				},
			},
		},
	}

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      srv.hostID,
		Name:    srv.hostName,
		Mode:    protocol.TransportLocal,
		Address: "mock://quotas-box",
	}, "quotas-token"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTesterWith(app.View, 1380, 1200, ui.TesterOptions{Now: baseNow})
	tt.Frame()

	// 1. Opening Usage page loads local usage.summary and sends ZERO unsolicited usage.quotas RPCs.
	app.openSettings(settingsPageUsage)
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return !app.usageLoading &&
			app.usageSummary != nil &&
			app.usageSummary.Totals.Turns == 2 &&
			tt.HasText("2 turns")
	}, "local usage summary rendered without probing quotas")

	if got := srv.recordedQuotasCalls(); len(got) != 0 {
		t.Fatalf("opening Usage page must send 0 usage.quotas RPC calls, got %+v", got)
	}
	if tt.HasText("Subscription Quotas") || tt.HasText("Checking subscription quotas…") {
		t.Fatalf("Usage page must not render inline quotas before opening drawer; texts=%v", tt.Texts())
	}
	// When drawer is closed, the tooltip matches the button label ("Refresh"), so MyGo's
	// HTML-AAM deduplication leaves Description empty (rather than "Refresh usage & quotas").
	if topBtn, ok := tt.AccessByRole(ui.RoleButton, "Refresh"); !ok || topBtn.Description != "" {
		t.Fatalf("top Refresh button description when drawer closed = %q (ok=%v), want empty (deduplicated from label 'Refresh')", topBtn.Description, ok)
	}

	// 2. Clicking top Refresh while drawer is closed refreshes usage.summary (RefreshPricing=true)
	// WITHOUT triggering usage.quotas! Filter changes while closed also send 0 usage.quotas RPCs.
	summaryBeforeClosedTop := len(srv.recordedSummaryCalls())
	usageTestClickRole(t, tt, ui.RoleButton, "Refresh")
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return len(srv.recordedSummaryCalls()) > summaryBeforeClosedTop && !app.usageLoading
	}, "top Refresh while drawer closed reloaded usage.summary")
	closedTopSummary := srv.recordedSummaryCalls()[summaryBeforeClosedTop:]
	if !closedTopSummary[len(closedTopSummary)-1].RefreshPricing {
		t.Fatalf("expected top Refresh while drawer closed to send RefreshPricing=true, got %+v", closedTopSummary)
	}
	usageTestClickRole(t, tt, ui.RoleRadio, "Codex")
	usageTestWaitFor(t, tt, 3*time.Second, func() bool { return !app.usageLoading }, "Codex filter summary settled")
	app.setUsageHarnessFilter("")
	usageTestWaitFor(t, tt, 3*time.Second, func() bool { return !app.usageLoading }, "All filter summary settled")

	// Stale window refocus and host->PhaseLive while drawer is closed refresh summary ONLY (0 usage.quotas RPCs).
	summaryBeforeStale := len(srv.recordedSummaryCalls())
	app.SetHeadlessWindowBlurredForTest(true)
	tt.Advance(client.UsageAutoRefreshInterval)
	app.SetHeadlessWindowBlurredForTest(false)
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return len(srv.recordedSummaryCalls()) > summaryBeforeStale && !app.usageRefreshInFlight
	}, "stale focus refresh while drawer closed reloaded summary")

	summaryBeforeHostLive := len(srv.recordedSummaryCalls())
	app.hosts = []client.HostState{
		{
			Host:  protocol.HostInfo{ID: srv.hostID, Name: srv.hostName, Mode: protocol.TransportLocal},
			Phase: client.PhaseConnectingLocal,
		},
	}
	app.SyncFromPool()
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return len(srv.recordedSummaryCalls()) > summaryBeforeHostLive && !app.usageRefreshInFlight
	}, "host becoming live while drawer closed reloaded summary")

	if got := srv.recordedQuotasCalls(); len(got) != 0 {
		t.Fatalf("closed-drawer top Refresh / filters / focus / host-live must send 0 usage.quotas RPCs, got %+v", got)
	}

	// 3. Clicking "Quotas" opens the slide-over drawer and triggers usage.quotas (ForceRefresh=false).
	// While blocked on quotasGate, the drawer displays its loading card cleanly.
	usageTestClickRole(t, tt, ui.RoleButton, "Quotas")
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return app.IsUsageQuotasDrawerOpen() &&
			app.usageQuotasLoading &&
			tt.HasText("Checking subscription quotas…")
	}, "Quotas drawer opened and displayed loading card while probe blocked")

	// Unblock initial quotas RPC and confirm ForceRefresh == false + 82% left renders.
	srv.mu.Lock()
	gate := srv.quotasGate
	srv.quotasGate = nil
	srv.mu.Unlock()
	close(gate)

	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		_, hasLabel := tt.AccessByRole(ui.RoleGroup, "82% left")
		return !app.usageQuotasLoading && tt.HasText("82%") && tt.HasText("left") && hasLabel
	}, "initial usage.quotas rendered 82% + left with accessible label inside drawer")
	initCalls := srv.recordedQuotasCalls()
	if len(initCalls) != 1 || initCalls[0].ForceRefresh {
		t.Fatalf("expected exactly 1 initial usage.quotas call with ForceRefresh=false, got %+v", initCalls)
	}

	// Verify drawer-header refresh button is a compact 28x28 icon-only ghost button.
	if qBtn, ok := tt.AccessByRole(ui.RoleButton, "Refresh quotas"); !ok || qBtn.Bounds.W < 27.5 || qBtn.Bounds.W > 28.5 || qBtn.Bounds.H < 27.5 || qBtn.Bounds.H > 28.5 {
		t.Fatalf("expected 28x28 icon-only ghost 'Refresh quotas' button in drawer header, got ok=%v bounds=%+v", ok, qBtn.Bounds)
	}

	// 4. Live NotifyUsageQuotasUpdated push updates drawer reactively without manual refresh
	// and shows the calm "Live" indicator for fresh codex_live readings.
	curClock := baseNow.Add(client.UsageAutoRefreshInterval)
	pushedAt := curClock.Add(-15 * time.Second)
	srv.pushCh <- protocol.UsageQuotasUpdatedPayload{
		HostID:      srv.hostID,
		GeneratedAt: pushedAt,
		Entries: []protocol.UsageQuotaEntry{
			{
				ID:           "live-codex",
				Harness:      protocol.HarnessCodex,
				DisplayName:  "Codex",
				Brand:        protocol.BrandCodex,
				Plan:         "Plus",
				AccountLabel: "a***@example.com",
				Status:       protocol.QuotaStatusReady,
				Source:       protocol.QuotaSourceCodexLive,
				FetchedAt:    &pushedAt,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "primary",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						UsedPercent:      59,
						RemainingPercent: 41,
						HasPercent:       true,
						ResetsAt:         &resets5h,
						Status:           protocol.QuotaWindowOK,
					},
				},
			},
		},
	}
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		_, has41 := tt.AccessByRole(ui.RoleGroup, "41% left")
		return tt.HasText("41%") && !tt.HasText("82%") && has41 && tt.HasText("Live")
	}, "live NotifyUsageQuotasUpdated push updated drawer ledger to 41% + Live")

	// 5. Dedicated drawer quota Refresh button sends usage.quotas with ForceRefresh == true.
	callsBeforeQuotaRefresh := len(srv.recordedQuotasCalls())
	usageTestClickRole(t, tt, ui.RoleButton, "Refresh quotas")
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return len(srv.recordedQuotasCalls()) > callsBeforeQuotaRefresh && !app.usageQuotasLoading
	}, "dedicated quota refresh button completed")
	gotQuotaRefresh := srv.recordedQuotasCalls()[callsBeforeQuotaRefresh:]
	if len(gotQuotaRefresh) == 0 || !gotQuotaRefresh[len(gotQuotaRefresh)-1].ForceRefresh {
		t.Fatalf("expected dedicated quota refresh button to pass ForceRefresh=true, got %+v", gotQuotaRefresh)
	}

	// 6. Top header refresh while drawer is open triggers BOTH usage.summary (RefreshPricing=true)
	// AND usage.quotas (ForceRefresh=true).
	summaryBeforeOpenTop := len(srv.recordedSummaryCalls())
	quotasBeforeOpenTop := len(srv.recordedQuotasCalls())
	app.triggerUsageHeaderRefresh()
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return len(srv.recordedSummaryCalls()) > summaryBeforeOpenTop &&
			len(srv.recordedQuotasCalls()) > quotasBeforeOpenTop &&
			!app.usageLoading &&
			!app.usageQuotasLoading
	}, "top header refresh while drawer open reloaded both summary and quotas")
	topSummary := srv.recordedSummaryCalls()[summaryBeforeOpenTop:]
	topQuotas := srv.recordedQuotasCalls()[quotasBeforeOpenTop:]
	if !topSummary[len(topSummary)-1].RefreshPricing {
		t.Fatalf("expected top header refresh to send RefreshPricing=true, got %+v", topSummary)
	}
	if !topQuotas[len(topQuotas)-1].ForceRefresh {
		t.Fatalf("expected top header refresh while drawer open to send ForceRefresh=true, got %+v", topQuotas)
	}

	// 7. Esc closes ONLY the drawer and keeps Usage page open; passive live push with Warning
	// updates usageQuotasAlertSeverity() even while drawer stays closed.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected Esc to close Quotas drawer")
	}
	if !app.settingsOpen || app.settingsPage != settingsPageUsage {
		t.Fatalf("expected Settings -> Usage to remain open after Esc closed drawer")
	}
	if got := app.usageQuotasAlertSeverity(); got != "" {
		t.Fatalf("healthy 41%% window should produce empty alert severity, got %q", got)
	}
	warnPushAt := curClock.Add(-5 * time.Second)
	srv.pushCh <- protocol.UsageQuotasUpdatedPayload{
		HostID:      srv.hostID,
		GeneratedAt: warnPushAt,
		Entries: []protocol.UsageQuotaEntry{
			{
				ID:          "live-codex",
				Harness:     protocol.HarnessCodex,
				DisplayName: "Codex",
				Brand:       protocol.BrandCodex,
				Status:      protocol.QuotaStatusReady,
				Source:      protocol.QuotaSourceCodexLive,
				FetchedAt:   &warnPushAt,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "primary",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						UsedPercent:      88,
						RemainingPercent: 12,
						HasPercent:       true,
						ResetsAt:         &resets5h,
						Status:           protocol.QuotaWindowWarning,
					},
				},
			},
		},
	}
	usageTestWaitFor(t, tt, 3*time.Second, func() bool {
		return app.usageQuotasAlertSeverity() == protocol.QuotaWindowWarning
	}, "passive live push updated alert severity dot while drawer closed")

	assertUsageReactiveHygieneClean(t, tt)
}

func TestUsageQuotasPendingOutcomeSequenceGuard(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	newer := &protocol.UsageQuotasResult{
		GeneratedAt: now,
		Entries: []protocol.UsageQuotaEntry{
			{ID: "newer", Harness: protocol.HarnessCodex, DisplayName: "Codex", Status: protocol.QuotaStatusReady},
		},
	}
	older := &protocol.UsageQuotasResult{
		GeneratedAt: now,
		Entries: []protocol.UsageQuotaEntry{
			{ID: "older", Harness: protocol.HarnessCodex, DisplayName: "Codex", Status: protocol.QuotaStatusReady},
		},
	}

	// 1. Newer outcome (seq=2) is queued first; slower older outcome (seq=1) must NOT overwrite it.
	app.usageQuotasReqSeq = 2
	app.usageQuotasLoading = true
	app.usageQuotasRefreshInFlight = true
	app.storePendingUsageQuotasOutcome(&pendingUsageQuotasOutcome{seq: 2, quotas: newer, silent: false})
	app.storePendingUsageQuotasOutcome(&pendingUsageQuotasOutcome{seq: 1, quotas: older, silent: false})
	app.drainPendingUsageQuotasResult()

	if app.usageQuotasLoading || app.usageQuotasRefreshInFlight {
		t.Fatalf("expected loading/inFlight cleared after draining seq=2")
	}
	if app.usageQuotas == nil || len(app.usageQuotas.Entries) != 1 || app.usageQuotas.Entries[0].ID != "newer" {
		t.Fatalf("unexpected usageQuotas after seq=2 drain: %+v", app.usageQuotas)
	}

	// 2. Stale outcome (seq=2) arriving while seq=3 is active is ignored.
	app.usageQuotasReqSeq = 3
	app.usageQuotasLoading = true
	app.usageQuotasRefreshInFlight = true
	app.storePendingUsageQuotasOutcome(&pendingUsageQuotasOutcome{seq: 2, quotas: older, silent: false})
	app.drainPendingUsageQuotasResult()
	if !app.usageQuotasLoading || !app.usageQuotasRefreshInFlight {
		t.Fatalf("stale seq=2 outcome prematurely cleared loading/inFlight for seq=3")
	}
	if app.usageQuotas.Entries[0].ID != "newer" {
		t.Fatalf("stale seq=2 clobbered usageQuotas: %+v", app.usageQuotas)
	}

	// 3. Silent error preserves existing quotas without flashing usageQuotasErr.
	app.storePendingUsageQuotasOutcome(&pendingUsageQuotasOutcome{seq: 3, errText: "transient", silent: true})
	app.drainPendingUsageQuotasResult()
	if app.usageQuotasErr != "" || app.usageQuotas == nil || app.usageQuotas.Entries[0].ID != "newer" {
		t.Fatalf("silent error corrupted state: err=%q quotas=%+v", app.usageQuotasErr, app.usageQuotas)
	}

	// 4. Non-silent error surfaces usageQuotasErr.
	app.usageQuotasReqSeq = 4
	app.usageQuotasLoading = true
	app.usageQuotasRefreshInFlight = true
	app.storePendingUsageQuotasOutcome(&pendingUsageQuotasOutcome{seq: 4, errText: "probe failed", silent: false})
	app.drainPendingUsageQuotasResult()
	if app.usageQuotasErr != "probe failed" {
		t.Fatalf("usageQuotasErr = %q, want %q", app.usageQuotasErr, "probe failed")
	}
}

func TestUsageQuotasLedgerAestheticOverhaulAndInvariants(t *testing.T) {
	// 1. Honest progress bar gating unit checks: ONLY true for real numeric percentage windows.
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	if !shouldRenderQuotaProgressBar(protocol.UsageQuotaWindow{HasPercent: true, RemainingPercent: 70}, false) {
		t.Fatalf("expected progress bar for normal HasPercent window")
	}
	if !shouldRenderQuotaProgressBar(protocol.UsageQuotaWindow{HasPercent: true, RemainingPercent: 0, Status: protocol.QuotaWindowExhausted}, false) {
		t.Fatalf("expected empty progress bar track for exhausted HasPercent window")
	}
	if shouldRenderQuotaProgressBar(protocol.UsageQuotaWindow{HasPercent: true, Unlimited: true}, false) {
		t.Fatalf("Unlimited window must NEVER render a progress bar")
	}
	if shouldRenderQuotaProgressBar(protocol.UsageQuotaWindow{HasPercent: true, RemainingPercent: 80}, true) {
		t.Fatalf("reset_pending window must NEVER render a progress bar")
	}
	if shouldRenderQuotaProgressBar(protocol.UsageQuotaWindow{HasPercent: false, DisplayText: "$12 / $50"}, false) {
		t.Fatalf("!HasPercent window must NEVER render a progress bar")
	}

	// 2. Render full ledger + action rail in zh-CN and en-US to verify:
	//    - Localized Antigravity group names ("Gemini Models" & "Claude and GPT models")
	//    - Zero raw English window.Note or entry.Note leak in zh-CN
	//    - Two-tone ZH ordering ("剩余" before "82%") and Exhausted ("已耗尽")
	//    - Live badge ("实时" / "Live") for fresh codex_live (< 60s) vs relative age when older
	//    - Stale amber "缓存 · 5分钟前" vs "缓存" when FetchedAt == nil
	//    - Compact action rail error row ("查询失败" + Retry button, raw error only in tooltip)
	//    - Explicit 2-column geometry (paired windows & paired groups side-by-side)
	//    - Ghost refresh button disabled when quotas.Refreshing == true (isUsageQuotasBusy bugfix)
	freshLive := now.Add(-20 * time.Second)
	staleAt := now.Add(-5 * time.Minute)
	future5h := now.Add(3*time.Hour + 15*time.Minute)
	future7d := now.Add(4*24*time.Hour + 2*time.Hour)

	app := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer app.Close()

	tt := ui.NewTesterWith(app.View, 1380, 1200, ui.TesterOptions{Now: now})
	app.openSettings(settingsPageUsage)
	app.usageSummary = &protocol.UsageSummaryResult{Range: protocol.UsageRange30D, To: now}
	app.usageLoading = false
	tt.Frame()
	usageTestClickRole(t, tt, ui.RoleButton, "订阅额度")
	tt.Frame()
	if !app.IsUsageQuotasDrawerOpen() {
		t.Fatalf("expected zh-CN '订阅额度' button to open Quotas drawer")
	}
	app.usageQuotas = &protocol.UsageQuotasResult{
		GeneratedAt: now,
		Entries: []protocol.UsageQuotaEntry{
			{
				ID:           "codex-live",
				Harness:      protocol.HarnessCodex,
				DisplayName:  "Codex",
				Brand:        protocol.BrandCodex,
				Plan:         "Plus",
				AccountLabel: "dev@example.com",
				Status:       protocol.QuotaStatusReady,
				Source:       protocol.QuotaSourceCodexLive,
				FetchedAt:    &freshLive,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "w-5h",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						UsedPercent:      18,
						RemainingPercent: 82,
						HasPercent:       true,
						ResetsAt:         &future5h,
						Status:           protocol.QuotaWindowOK,
						Note:             "You have not used any of your 5-hour quota.",
					},
					{
						ID:               "w-7d",
						Label:            "7d",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						UsedPercent:      100,
						RemainingPercent: 0,
						HasPercent:       true,
						ResetsAt:         &future7d,
						Status:           protocol.QuotaWindowExhausted,
					},
				},
			},
			{
				ID:          "agy-grouped",
				Harness:     protocol.HarnessAntigravity,
				DisplayName: "Antigravity",
				Brand:       protocol.BrandAntigravity,
				Plan:        "Pro",
				Status:      protocol.QuotaStatusStale,
				Stale:       true,
				FetchedAt:   &staleAt,
				Windows: []protocol.UsageQuotaWindow{
					{
						ID:               "g-5h",
						Group:            "Gemini Models",
						GroupDescription: "Internal raw English group description",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						UsedPercent:      20,
						RemainingPercent: 80,
						HasPercent:       true,
						ResetsAt:         &future5h,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "g-weekly",
						Group:            "Gemini Models",
						Label:            "Weekly",
						WindowKind:       protocol.QuotaWindowKindWeekly,
						UsedPercent:      35,
						RemainingPercent: 65,
						HasPercent:       true,
						ResetsAt:         &future7d,
						Status:           protocol.QuotaWindowOK,
					},
					{
						ID:               "c-5h",
						Group:            "Claude and GPT models",
						Label:            "5h",
						WindowKind:       protocol.QuotaWindowKind5H,
						UsedPercent:      85,
						RemainingPercent: 15,
						HasPercent:       true,
						ResetsAt:         &future5h,
						Status:           protocol.QuotaWindowWarning,
					},
				},
			},
			{
				ID:          "omp-no-windows",
				Harness:     protocol.HarnessOMP,
				DisplayName: "OMP · ReadyEmpty",
				Brand:       protocol.BrandOMP,
				Status:      protocol.QuotaStatusStale,
				Stale:       true,
				Note:        "Raw English fallback note must not leak",
				Windows:     []protocol.UsageQuotaWindow{},
			},
			{
				ID:          "rail-auth",
				Harness:     protocol.HarnessCodex,
				DisplayName: "Codex Work",
				Brand:       protocol.BrandCodex,
				Status:      protocol.QuotaStatusAuthRequired,
				Windows:     []protocol.UsageQuotaWindow{},
			},
			{
				ID:          "rail-err",
				Harness:     protocol.HarnessOMP,
				DisplayName: "OMP · Anthropic",
				Brand:       protocol.BrandAnthropic,
				Status:      protocol.QuotaStatusError,
				Error:       "raw CLI exit status 1 stderr",
				Windows:     []protocol.UsageQuotaWindow{},
			},
			{
				ID:          "unsup-droid",
				Harness:     protocol.HarnessDroid,
				DisplayName: "Droid",
				Brand:       protocol.BrandDroid,
				Status:      protocol.QuotaStatusUnsupported,
				Windows:     []protocol.UsageQuotaWindow{},
			},
			{
				ID:          "unsup-opencode",
				Harness:     protocol.HarnessOpenCode,
				DisplayName: "OpenCode",
				Brand:       protocol.BrandOpenCode,
				Status:      protocol.QuotaStatusUnsupported,
				Windows:     []protocol.UsageQuotaWindow{},
			},
		},
	}
	app.notifyAll()
	tt.Frame()

	for _, want := range []string{
		"实时",
		"剩余",
		"82%",
		"已耗尽",
		"缓存 · 5分钟前",
		"缓存",
		"Gemini 模型",
		"Claude 与 GPT 模型",
		"暂未上报活跃的限额窗口。",
		"未登录",
		"codex login",
		"查询失败",
		"重试",
		"Droid、OpenCode 暂不支持本机 CLI 额度查询。",
	} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN overhaul view missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Zero raw English note / description / error body leak in zh-CN.
	for _, forbidden := range []string{
		"You have not used any of your 5-hour quota.",
		"Internal raw English group description",
		"Raw English fallback note must not leak",
		"raw CLI exit status 1 stderr",
		"Claude and GPT models",
	} {
		if tt.HasText(forbidden) {
			t.Fatalf("zh-CN overhaul view leaked forbidden raw text %q; texts=%v", forbidden, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if txt == "0%" || txt == "0% 剩余" {
			t.Fatalf("exhausted window must render 已耗尽 rather than %q; texts=%v", txt, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "0% 剩余"); ok {
		t.Fatalf("exhausted window must not expose '0%% 剩余' RoleGroup; access=%+v", tt.AccessAll())
	}

	// Verify Chinese two-tone ordering ("剩余" sits to the left of "82%") and drawer-tuned 2-column grid alignment.
	unitRect, okU := tt.Find("剩余")
	valRect, okV := tt.Find("82%")
	if !okU || !okV || unitRect.X >= valRect.X {
		t.Fatalf("expected zh-CN muted unit '剩余' (X=%.1f) left of '82%%' (X=%.1f)", unitRect.X, valRect.X)
	}
	exhRect, okExh := tt.Find("已耗尽")
	if !okExh || exhRect.X <= valRect.X || exhRect.Y < valRect.Y-4 || exhRect.Y > valRect.Y+4 {
		t.Fatalf("expected Codex 5h ('82%%'=%+v) and 7d ('已耗尽'=%+v) side-by-side in 2-column grid", valRect, exhRect)
	}
	// Named groups stack vertically inside the 500px drawer, while windows inside a group sit side-by-side in 2 columns.
	gemRect, okG := tt.Find("Gemini 模型")
	claudeRect, okC := tt.Find("Claude 与 GPT 模型")
	if !okG || !okC || claudeRect.Y <= gemRect.Y {
		t.Fatalf("expected named groups stacked vertically inside drawer: gem=%+v claude=%+v", gemRect, claudeRect)
	}
	gem5hRect, okG5 := tt.Find("80%")
	gemWkRect, okGW := tt.Find("65%")
	if !okG5 || !okGW || gemWkRect.X <= gem5hRect.X || gemWkRect.Y < gem5hRect.Y-4 || gemWkRect.Y > gem5hRect.Y+4 {
		t.Fatalf("expected Gemini group windows ('80%%'=%+v, '65%%'=%+v) side-by-side in 2-column grid", gem5hRect, gemWkRect)
	}
	// Verify a lone odd window stays half-width and never stretches into the right column.
	app.usageQuotas.Entries = append(app.usageQuotas.Entries, protocol.UsageQuotaEntry{
		ID:          "omp-single-window",
		Harness:     protocol.HarnessOMP,
		DisplayName: "OMP · Single",
		Brand:       protocol.BrandOMP,
		Status:      protocol.QuotaStatusReady,
		FetchedAt:   &freshLive,
		Windows: []protocol.UsageQuotaWindow{
			{
				ID:         "only-spend",
				Label:      "Spending limit",
				WindowKind: protocol.QuotaWindowKindSpend,
				Unlimited:  true,
				Status:     protocol.QuotaWindowOK,
			},
		},
	})
	app.notifyUsage()
	tt.Frame()
	unlimRect, okUnlim := tt.Find("无限制")
	if !okUnlim || unlimRect.X+unlimRect.W >= exhRect.X {
		t.Fatalf("lone odd window must stay in left half column (< rightCol.X=%.1f), got 无限制=%+v", exhRect.X, unlimRect)
	}

	// Verify error rail Retry button is interactive and clickable.
	if retryBtn, ok := tt.AccessByRole(ui.RoleButton, "重试"); !ok || retryBtn.Disabled {
		t.Fatalf("expected enabled ghost Retry button in action rail; ok=%v acc=%+v", ok, retryBtn)
	}

	// Click Chinese auth command copy chip and confirm clipboard + localized toast.
	usageTestClickRole(t, tt, ui.RoleButton, "复制 codex login")
	tt.Frame()
	if got := app.readClipboardText(); got != "codex login" {
		t.Fatalf("clipboard = %q, want %q", got, "codex login")
	}
	if !tt.HasText("已复制 codex login") {
		t.Fatalf("expected zh-CN copy toast '已复制 codex login'; texts=%v", tt.Texts())
	}

	// Verify ghost refresh button disabled state tracks daemon Refreshing flag via isUsageQuotasBusy().
	app.usageQuotas.Refreshing = true
	app.notifyUsage()
	tt.Frame()
	if qBtn, ok := tt.AccessByRole(ui.RoleButton, "刷新额度"); !ok || !qBtn.Disabled {
		t.Fatalf("expected ghost quota refresh button disabled while quotas.Refreshing=true; ok=%v acc=%+v", ok, qBtn)
	}
	app.usageQuotas.Refreshing = false
	app.notifyUsage()
	tt.Frame()
	if qBtn, ok := tt.AccessByRole(ui.RoleButton, "刷新额度"); !ok || qBtn.Disabled {
		t.Fatalf("expected ghost quota refresh button enabled after quotas.Refreshing=false; ok=%v acc=%+v", ok, qBtn)
	}

	// Verify EN two-tone ordering ("82%" left of "left"), "Exhausted", "Check failed", and "Retry".
	app.localeOverride = "en-US"
	app.notifyAll()
	tt.Frame()
	for _, want := range []string{"Live", "Exhausted", "Cached · 5m ago", "Not signed in", "Check failed", "Retry"} {
		if !tt.HasText(want) {
			t.Fatalf("en-US overhaul view missing %q; texts=%v", want, tt.Texts())
		}
	}
	enValRect, okEV := tt.Find("82%")
	enUnitRect, okEU := tt.Find("left")
	if !okEV || !okEU || enValRect.X >= enUnitRect.X {
		t.Fatalf("expected en-US '82%%' (X=%.1f) left of muted unit 'left' (X=%.1f)", enValRect.X, enUnitRect.X)
	}

	assertUsageReactiveHygieneClean(t, tt)
}
