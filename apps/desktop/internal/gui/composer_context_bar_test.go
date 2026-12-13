package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"image"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type ctxPipeStream struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	br  *bufio.Reader
	wmu sync.Mutex
}

func newCtxPipeStream(r *io.PipeReader, w *io.PipeWriter) *ctxPipeStream {
	return &ctxPipeStream{r: r, w: w, br: bufio.NewReader(r)}
}

func (s *ctxPipeStream) ReadFrame(_ context.Context) ([]byte, error) {
	line, err := s.br.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	return line, nil
}

func (s *ctxPipeStream) WriteFrame(_ context.Context, payload []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := s.w.Write(append(payload, '\n')); err != nil {
		return err
	}
	return nil
}

func (s *ctxPipeStream) Close() error {
	_ = s.w.Close()
	return s.r.Close()
}

func (s *ctxPipeStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

type ctxMockDaemon struct {
	mu        sync.Mutex
	hostID    string
	hostName  string
	harnesses []protocol.HarnessInfo
	projects  []protocol.Project
	worktrees map[string][]protocol.WorktreeInfo
	sessions  []protocol.Session
	events    []protocol.EventEnvelope
	seq       atomic.Uint64
}

func (d *ctxMockDaemon) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (d *ctxMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := newCtxPipeStream(s2cR, c2sW)
	srv := newCtxPipeStream(c2sR, s2cW)
	go d.serve(srv)
	return cli, nil
}

func (d *ctxMockDaemon) serve(st *ctxPipeStream) {
	defer st.Close()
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
		sendOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		d.mu.Lock()
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-ctxtest",
				HostID:        d.hostID,
				HostName:      d.hostName,
				CurrentSeq:    d.seq.Load(),
				Harnesses:     append([]protocol.HarnessInfo(nil), d.harnesses...),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{
				Events:     append([]protocol.EventEnvelope(nil), d.events...),
				CurrentSeq: d.seq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(append([]protocol.Project(nil), d.projects...))
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sendOK(append([]protocol.WorktreeInfo(nil), d.worktrees[p.ProjectID]...))
		case protocol.MethodSessionList:
			sendOK(append([]protocol.Session(nil), d.sessions...))
		default:
			sendOK(map[string]any{})
		}
		d.mu.Unlock()
	}
}

func TestComposerContextBarPoolBridgeProjectionAndModelSwitch(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	evMsg, err := protocol.NewEventEnvelope(1, 1, "sess-ctx", "turn-1", now, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "a-1",
		Role:      protocol.RoleAssistant,
		Content:   "Context projection verified.",
	})
	if err != nil {
		t.Fatalf("new message event: %v", err)
	}
	evDone, err := protocol.NewEventEnvelope(2, 2, "sess-ctx", "turn-1", now.Add(2*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		DurationMs: 2000,
		Model:      "anthropic/claude-opus-4-6",
		Usage: &protocol.TokenUsage{
			InputTokens:   44_000,
			OutputTokens:  4_200,
			ContextTokens: 48_200,
			ContextWindow: 200_000,
		},
	})
	if err != nil {
		t.Fatalf("new turn completed event: %v", err)
	}

	mock := &ctxMockDaemon{
		hostID:   "host-ctx",
		hostName: "ctxbox",
		harnesses: []protocol.HarnessInfo{
			{
				Kind:      protocol.HarnessOMP,
				Available: true,
				Models: []protocol.ModelInfo{
					{ID: "anthropic/claude-opus-4-6", DisplayName: "Claude Opus 4.6", ContextWindow: 200_000, Default: true},
					{ID: "custom/internal-64k", DisplayName: "Internal 64K", ContextWindow: 64_000},
					{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
				},
			},
			{
				Kind:      protocol.HarnessCodex,
				Available: true,
				Models: []protocol.ModelInfo{
					{ID: "gpt-5.3-codex", DisplayName: "GPT-5.3 Codex", ContextWindow: 400_000, Default: true},
				},
			},
		},
		projects: []protocol.Project{
			{ID: "proj-ctx", HostID: "host-ctx", Name: "ctx-repo", RootPath: "/ws/ctx", DefaultBranch: "main"},
		},
		worktrees: map[string][]protocol.WorktreeInfo{
			"proj-ctx": {{ID: "wt-ctx", ProjectID: "proj-ctx", Name: "main", Path: "/ws/ctx", Branch: "main", IsMain: true}},
		},
		sessions: []protocol.Session{
			{
				ID:         "sess-ctx",
				ProjectID:  "proj-ctx",
				HostID:     "host-ctx",
				WorktreeID: "wt-ctx",
				Title:      "Context projection check",
				Harness:    protocol.HarnessOMP,
				Model:      "anthropic/claude-opus-4-6",
				Status:     protocol.SessionIdle,
				Capabilities: protocol.Capabilities{
					SupportsModelSwitch: true,
				},
				CreatedAt: now,
				UpdatedAt: now.Add(2 * time.Second),
			},
		},
		events: []protocol.EventEnvelope{*evMsg, *evDone},
	}
	mock.seq.Store(2)

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          mock,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.AddHost(protocol.HostInfo{
		ID:            mock.hostID,
		Name:          mock.hostName,
		Mode:          protocol.TransportLocal,
		Address:       "mock://" + mock.hostName,
		ZeroTelemetry: true,
	}, "tok-ctx"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, mock.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if err := pool.HydrateHostWorkspace(ctx, mock.hostID); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()
	app.SyncFromPool()

	th := app.activeThread()
	if th == nil || th.ID != "sess-ctx" {
		t.Fatalf("expected active thread sess-ctx, got %+v", th)
	}
	if !th.ContextUsage.Valid() {
		t.Fatalf("expected valid projected th.ContextUsage, got %+v", th.ContextUsage)
	}
	if th.ContextUsage.UsedTokens != 48_200 || th.ContextUsage.MaxTokens != 200_000 || th.ContextUsage.Level != client.ContextLevelNormal {
		t.Fatalf("unexpected projected ContextUsage: %+v", th.ContextUsage)
	}

	// Switching th.ModelLabel to a custom 64K catalog model immediately recomputes
	// the denominator to 64,000 (~75.3% -> warning) before the next snapshot arrives.
	th.ModelLabel = "custom/internal-64k"
	switched := app.activeComposerContextUsage()
	if !switched.Valid() || switched.UsedTokens != 48_200 || switched.MaxTokens != 64_000 || switched.Level != client.ContextLevelWarning {
		t.Fatalf("expected immediate 64K warning recomputation after model switch, got %+v", switched)
	}

	// Switching th.ModelLabel to a built-in 1M model recomputes denominator via protocol lookup.
	th.ModelLabel = "gemini-4-neon"
	big := app.activeComposerContextUsage()
	if !big.Valid() || big.UsedTokens != 48_200 || big.MaxTokens != 1_000_000 || big.Level != client.ContextLevelNormal {
		t.Fatalf("expected immediate 1M normal recomputation after switching to gemini-4-neon, got %+v", big)
	}

	// Draft mode (no active thread, active project selected) resolves a 0% baseline
	// against the selected/default model and tracks draftModel changes immediately.
	app.draftProjectMode = true
	app.activeThreadID = ""
	app.preferredHarness = protocol.HarnessCodex
	app.draftModel = "gpt-5.3-codex"
	draftCodex := app.activeComposerContextUsage()
	if !draftCodex.Valid() || draftCodex.UsedTokens != 0 || draftCodex.MaxTokens != 400_000 || draftCodex.Percent != 0 {
		t.Fatalf("expected 0/400K draft baseline for gpt-5.3-codex, got %+v", draftCodex)
	}

	app.preferredHarness = protocol.HarnessOMP
	app.draftModel = "custom/internal-64k"
	draftCustom := app.activeComposerContextUsage()
	if !draftCustom.Valid() || draftCustom.UsedTokens != 0 || draftCustom.MaxTokens != 64_000 {
		t.Fatalf("expected 0/64K draft baseline after draft model switch, got %+v", draftCustom)
	}
}

func TestComposerContextBarFormattingBilingual(t *testing.T) {
	u := client.BuildContextWindowUsage(48_200, 200_000, "anthropic/claude-opus-4-6", false, false)

	tipEn := formatComposerContextTooltip(u, "en-US")
	if tipEn != "Context window 24% · Used 48.2K / 200K · Free 152K · anthropic/claude-opus-4-6" {
		t.Fatalf("unexpected en-US tooltip: %q", tipEn)
	}
	tipZh := formatComposerContextTooltip(u, "zh-CN")
	if tipZh != "上下文窗口 24% · 已用 4.82万 / 20万 · 剩余 15.2万 · anthropic/claude-opus-4-6" {
		t.Fatalf("unexpected zh-CN tooltip: %q", tipZh)
	}

	partsEn := formatComposerContextBreakdownParts(u, "en-US")
	if strings.Join(partsEn, " | ") != "Used 48.2K | Limit 200K | Free 152K" {
		t.Fatalf("unexpected en-US breakdown parts: %v", partsEn)
	}
	partsZh := formatComposerContextBreakdownParts(u, "zh-CN")
	if strings.Join(partsZh, " | ") != "已用 4.82万 | 上限 20万 | 剩余 15.2万" {
		t.Fatalf("unexpected zh-CN breakdown parts: %v", partsZh)
	}

	// Without model ID + estimated prefix + large 亿/M counts.
	hugeEst := client.BuildContextWindowUsage(125_000_000, 200_000_000, "", true, false)
	if got := formatComposerContextTooltip(hugeEst, "en-US"); got != "Context window ~62% · Used ~125M / 200M · Free ~75M" {
		t.Fatalf("unexpected en-US huge estimated tooltip: %q", got)
	}
	if got := formatComposerContextTooltip(hugeEst, "zh-CN"); got != "上下文窗口 ~62% · 已用 ~1.25亿 / 2亿 · 剩余 ~7500万" {
		t.Fatalf("unexpected zh-CN huge estimated tooltip: %q", got)
	}

	// Draft 0% baseline has no ~ prefix.
	zeroDraft := client.BuildContextWindowUsage(0, 1_000_000, "gemini-4-neon", false, false)
	if got := formatComposerContextTooltip(zeroDraft, "en-US"); got != "Context window 0% · Used 0 / 1M · Free 1M · gemini-4-neon" {
		t.Fatalf("unexpected en-US zero draft tooltip: %q", got)
	}
	if got := formatComposerContextTooltip(zeroDraft, "zh-CN"); got != "上下文窗口 0% · 已用 0 / 100万 · 剩余 100万 · gemini-4-neon" {
		t.Fatalf("unexpected zh-CN zero draft tooltip: %q", got)
	}
}

func TestComposerContextBarWCAGAAContrastAllBuiltinThemes(t *testing.T) {
	const minAA = 4.5
	for _, spec := range BuiltinThemes() {
		u := spec.UI
		tok := spec.Tokens
		normalCol := ContextUsageLevelColor(spec, client.ContextLevelNormal)
		warnCol := ContextUsageLevelColor(spec, client.ContextLevelWarning)
		critCol := ContextUsageLevelColor(spec, client.ContextLevelCritical)

		checks := []struct {
			name string
			fg   style.Color
			bg   style.Color
		}{
			{"NormalBar/ComposerBg", normalCol, spec.ComposerBg},
			{"NormalBar/Background", normalCol, u.Background},
			{"NormalBar/SurfaceHover", normalCol, u.SurfaceHover},
			{"NormalBar/TrayBg", normalCol, tok.TrayBg},
			{"WarningBar/ComposerBg", warnCol, spec.ComposerBg},
			{"WarningBar/Background", warnCol, u.Background},
			{"WarningBar/SurfaceHover", warnCol, u.SurfaceHover},
			{"WarningBar/TrayBg", warnCol, tok.TrayBg},
			{"CriticalBar/ComposerBg", critCol, spec.ComposerBg},
			{"CriticalBar/Background", critCol, u.Background},
			{"CriticalBar/SurfaceHover", critCol, u.SurfaceHover},
			{"CriticalBar/TrayBg", critCol, tok.TrayBg},
			{"NormalReadout/ComposerBg", u.TextMuted, spec.ComposerBg},
			{"NormalReadout/SurfaceHover", u.TextMuted, u.SurfaceHover},
			{"BreakdownText/TrayBg", u.TextMuted, tok.TrayBg},
		}
		for _, chk := range checks {
			if ratio := ContrastRatio(chk.fg, chk.bg); ratio < minAA {
				t.Errorf("theme %q %s failed WCAG AA: %.2f:1 < %.1f:1", spec.Name, chk.name, ratio, minAA)
			}
		}
	}
}

func cropImageRect(img *image.RGBA, r ui.Rect) []uint8 {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	x0 := max(b.Min.X, int(r.X))
	y0 := max(b.Min.Y, int(r.Y))
	x1 := min(b.Max.X, int(r.X+r.W))
	y1 := min(b.Max.Y, int(r.Y+r.H))
	if x1 <= x0 || y1 <= y0 {
		return nil
	}
	out := make([]uint8, 0, (x1-x0)*(y1-y0)*4)
	for y := y0; y < y1; y++ {
		off := img.PixOffset(x0, y)
		out = append(out, img.Pix[off:off+(x1-x0)*4]...)
	}
	return out
}

func bytesDiffCount(a, b []uint8) int {
	n := min(len(a), len(b))
	diffs := 0
	for i := 0; i < n; i += 4 {
		if a[i] != b[i] || a[i+1] != b[i+1] || a[i+2] != b[i+2] || a[i+3] != b[i+3] {
			diffs++
		}
	}
	return diffs
}

func TestComposerContextBarHeadlessRenderLevelsPixelsToggleAndHygiene(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	// Smoke thread sshThread starts with seeded 48.2K / 200K (24%).
	th.PendingApproval = nil
	app.planSteps = nil

	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})

	// 1. Normal level (24%) renders cleanly as percentage-only readout with zero frame spin.
	wantNormal := "24%"
	if !tt.HasText(wantNormal) {
		t.Fatalf("expected normal context readout %q; texts=%v", wantNormal, tt.Texts())
	}
	if tt.HasText("48.2K/200K") {
		t.Fatalf("expected percentage-only readout without compact token ratio; texts=%v", tt.Texts())
	}
	if tt.FrameRequested() {
		t.Fatal("headless composer context bar must not schedule animation frames")
	}

	// Capture top-edge pixel band of chat-composer (just above composer-input).
	composerField, ok := tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok {
		t.Fatalf("missing composer-input RoleTextField; access=%+v", tt.AccessAll())
	}
	topEdgeBand := ui.Rect{
		X: composerField.Bounds.X,
		Y: max(float32(0), composerField.Bounds.Y-14),
		W: composerField.Bounds.W,
		H: 8,
	}
	normalTopEdgePx := cropImageRect(tt.Image(), topEdgeBand)

	// 2. Click composer-context-usage button to toggle inline breakdown open & closed,
	//    strictly preserving Vim NORMAL mode and IME off.
	ctxBtn, ok := tt.AccessByRole(ui.RoleButton, "Context window · "+wantNormal)
	if !ok {
		t.Fatalf("missing composer-context-usage RoleButton; access=%+v", tt.AccessAll())
	}
	if ctxBtn.Expanded {
		t.Fatal("expected context breakdown collapsed by default")
	}
	if tt.HasText("Used 48.2K") {
		t.Fatal("breakdown must stay hidden before clicking")
	}
	tt.ClickAt(ui.Point{X: ctxBtn.Bounds.X + ctxBtn.Bounds.W/2, Y: ctxBtn.Bounds.Y + ctxBtn.Bounds.H/2})
	for _, want := range []string{"Used 48.2K", "Limit 200K", "Free 152K", "anthropic/claude-opus-4-6"} {
		if !tt.HasText(want) {
			t.Fatalf("expanded context breakdown missing %q; texts=%v", want, tt.Texts())
		}
	}
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().InputMethodEnabled() {
		t.Fatalf("clicking context usage must preserve Vim NORMAL mode and IME off; mode=%s ime=%v",
			app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}

	// Switch to zh-CN while expanded -> percentage readout & localized breakdown update immediately.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	for _, want := range []string{"24%", "已用 4.82万", "上限 20万", "剩余 15.2万"} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN context usage missing %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("4.82万/20万") {
		t.Fatalf("expected zh-CN percentage-only readout without compact token ratio; texts=%v", tt.Texts())
	}

	// Collapse in zh-CN, return to en-US.
	zhBtn, ok := tt.AccessByRole(ui.RoleButton, "上下文窗口 · 24%")
	if !ok {
		t.Fatalf("missing zh-CN composer-context-usage button; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: zhBtn.Bounds.X + zhBtn.Bounds.W/2, Y: zhBtn.Bounds.Y + zhBtn.Bounds.H/2})
	if tt.HasText("已用 4.82万") {
		t.Fatal("expected context breakdown collapsed after second click")
	}
	app.localeOverride = "en-US"
	app.notifyAll()
	tt.Frame()

	// 3. Warning level (>= 70%) and Critical level (>= 90%) update readout AND visibly repaint top-edge bar pixels.
	th.ContextUsage = client.BuildContextWindowUsage(156_000, 200_000, "anthropic/claude-opus-4-6", false, false)
	app.notifyTimeline()
	tt.Frame()
	if !tt.HasText("78%") || tt.HasText("156K/200K") {
		t.Fatalf("expected warning percentage-only readout 78%%; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Context window · 78%"); !ok {
		t.Fatalf("missing warning composer-context-usage button; access=%+v", tt.AccessAll())
	}
	warningTopEdgePx := cropImageRect(tt.Image(), topEdgeBand)
	if diffs := bytesDiffCount(normalTopEdgePx, warningTopEdgePx); diffs == 0 {
		t.Fatal("expected top-edge progress bar pixels to visibly update between 24% normal and 78% warning")
	}

	th.ContextUsage = client.BuildContextWindowUsage(190_000, 200_000, "anthropic/claude-opus-4-6", false, false)
	app.notifyTimeline()
	tt.Frame()
	if !tt.HasText("95%") || tt.HasText("190K/200K") {
		t.Fatalf("expected critical percentage-only readout 95%%; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Context window · 95%"); !ok {
		t.Fatalf("missing critical composer-context-usage button; access=%+v", tt.AccessAll())
	}
	criticalTopEdgePx := cropImageRect(tt.Image(), topEdgeBand)
	if diffs := bytesDiffCount(warningTopEdgePx, criticalTopEdgePx); diffs == 0 {
		t.Fatal("expected top-edge progress bar pixels to visibly update between 78% warning and 95% critical")
	}

	// 4. Draft mode (0% baseline): shows percentage-only 0% and repaints unfilled top-edge rail.
	app.draftProjectMode = true
	app.activeThreadID = ""
	app.preferredHarness = protocol.HarnessCodex
	app.draftModel = "gpt-5.3-codex"
	app.notifyWorkspace()
	tt.Frame()
	if !tt.HasText("0%") || tt.HasText("0/400K") {
		t.Fatalf("expected 0%% draft percentage-only readout; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Context window · 0%"); !ok {
		t.Fatalf("missing draft composer-context-usage button; access=%+v", tt.AccessAll())
	}
	draftTopEdgePx := cropImageRect(tt.Image(), topEdgeBand)
	if diffs := bytesDiffCount(criticalTopEdgePx, draftTopEdgePx); diffs == 0 {
		t.Fatal("expected top-edge progress bar pixels to visibly clear fill in 0% draft mode")
	}

	// Theme flip under draft mode -> clean rebuild.
	app.selectThemeByName("Dusk Light")
	app.notifyAll()
	tt.Frame()
	if !tt.HasText("0%") {
		t.Fatalf("expected 0%% draft readout after theme flip; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Context window · 0%"); !ok {
		t.Fatalf("missing draft composer-context-usage button after theme flip; access=%+v", tt.AccessAll())
	}

	// 5. Zero reactive hygiene violations.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Errorf("detected %d static effects:\n%v", len(s), s)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}

func TestComposerContextBarMinWindow920x580ZeroClipping(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	app.sidebarOpen = true
	app.rightPanelOpen = true
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	th.PendingApproval = nil
	th.Status = protocol.SessionRunning
	th.Capabilities.CanSteer = true
	th.Capabilities.SupportsCancel = true
	th.ContextUsage = client.BuildContextWindowUsage(184_000, 200_000, "anthropic/claude-opus-4-6", false, true)

	tt := ui.NewTester(app.View, 920, 580)

	// Type draft so Stop + Queue + Steer + Context Usage all share the bottom row at 920x580.
	tt.Type("i")
	tt.Type("Check narrow composer context bar")
	tt.Key(0, ui.KeyEscape)

	composerField, ok := tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok {
		t.Fatalf("missing composer-input at 920x580; access=%+v", tt.AccessAll())
	}
	if tt.HasText("184K/200K") {
		t.Fatalf("expected percentage-only context readout at 920x580; texts=%v", tt.Texts())
	}
	ctxBtn, ok := tt.AccessByRole(ui.RoleButton, "Context window · 92%")
	if !ok {
		t.Fatalf("missing composer-context-usage button at 920x580; access=%+v", tt.AccessAll())
	}
	steerBtn, ok := tt.AccessByRole(ui.RoleButton, "Steer")
	if !ok {
		t.Fatalf("missing Steer button at 920x580; access=%+v", tt.AccessAll())
	}
	accessBtn, ok := tt.AccessByRole(ui.RoleButton, "Full access")
	if !ok {
		t.Fatalf("missing composer-access-chip button at 920x580; access=%+v", tt.AccessAll())
	}
	whereBtn, ok := tt.AccessByRole(ui.RoleButton, "feat/wss")
	if !ok {
		t.Fatalf("missing composer-where-chip button at 920x580; access=%+v", tt.AccessAll())
	}

	minX := composerField.Bounds.X - 16
	maxX := composerField.Bounds.X + composerField.Bounds.W + 16
	for _, item := range []struct {
		name string
		b    ui.Rect
	}{
		{"composer-context-usage", ctxBtn.Bounds},
		{"btn-send-turn(Steer)", steerBtn.Bounds},
		{"composer-access-chip", accessBtn.Bounds},
		{"composer-where-chip", whereBtn.Bounds},
	} {
		if item.b.W <= 0 || item.b.H <= 0 {
			t.Fatalf("%s has empty bounds: %+v", item.name, item.b)
		}
		if item.b.X < minX-1 || item.b.X+item.b.W > maxX+1 {
			t.Fatalf("%s clipped horizontally at 920x580: bounds=%+v composerRange=[%.1f..%.1f]",
				item.name, item.b, minX, maxX)
		}
	}

	// Expand inline breakdown drawer at 920x580 -> stays within composer bounds with zero clipping.
	tt.ClickAt(ui.Point{X: ctxBtn.Bounds.X + ctxBtn.Bounds.W/2, Y: ctxBtn.Bounds.Y + ctxBtn.Bounds.H/2})
	if !tt.HasText("Used 184K") || !tt.HasText("Limit 200K") || !tt.HasText("Free 16K") {
		t.Fatalf("expected expanded breakdown at 920x580; texts=%v", tt.Texts())
	}
	if r, ok := tt.Find("Free 16K"); !ok || r.X < minX-1 || r.X+r.W > maxX+1 {
		t.Fatalf("expanded breakdown 'Free 16K' clipped at 920x580: ok=%v rect=%+v composerRange=[%.1f..%.1f]",
			ok, r, minX, maxX)
	}
}
