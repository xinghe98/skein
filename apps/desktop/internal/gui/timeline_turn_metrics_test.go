package gui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestTimelineTurnMetricsPoolBridgeProjection(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	sess := protocol.Session{
		ID:        "sess-metrics-proj",
		Harness:   protocol.HarnessOMP,
		Status:    protocol.SessionRunning,
		UpdatedAt: t0,
	}

	// 1. Multi-segment completed turn (2 assistant messages sharing TurnID "t1") +
	//    live streaming turn ("t2") + unkeyed completed/streaming assistant messages.
	tl := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Implement pinning", Timestamp: t0},
			{ID: "a1-seg1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Checking tls.go...", Streaming: false, Timestamp: t0.Add(time.Second)},
			{ID: "a1-seg2", Seq: 4, TurnID: "t1", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Done implementing pinning.", Streaming: false, Timestamp: t0.Add(5 * time.Second)},
			{ID: "u2", Seq: 5, TurnID: "t2", Role: protocol.RoleUser, Content: "Add tests", Timestamp: t0.Add(6 * time.Second)},
			{ID: "a2-live", Seq: 6, TurnID: "t2", Role: protocol.RoleAssistant, Harness: protocol.HarnessCodex, Content: "Writing unit tests for TLS verification...", Streaming: true, Timestamp: t0.Add(7 * time.Second)},
			{ID: "a-unkeyed-done", Seq: 7, TurnID: "", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Legacy unkeyed completed reply.", Streaming: false, Timestamp: t0.Add(8 * time.Second)},
			{ID: "a-unkeyed-live", Seq: 8, TurnID: "", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Streaming unkeyed reply content for fallback token estimation.", Streaming: true, Timestamp: t0.Add(9 * time.Second)},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th1", Seq: 3, TurnID: "t1", Content: "Analyzing verify callback", DurationMs: 900, Completed: true, Timestamp: t0.Add(2 * time.Second)},
		},
		Turns: map[string]client.TurnSummary{
			"t1": {
				TurnID:         "t1",
				Completed:      true,
				DurationMs:     4800,
				StartedAt:      t0,
				FirstTokenAt:   t0.Add(420 * time.Millisecond),
				LastTokenAt:    t0.Add(4800 * time.Millisecond),
				ActiveStreamMs: 3200,
				Usage: &protocol.TokenUsage{
					InputTokens:     9620,
					OutputTokens:    2180,
					ReasoningTokens: 440,
					CachedTokens:    600,
				},
			},
			"t2": {
				TurnID:                "t2",
				Completed:             false,
				StartedAt:             t0.Add(6 * time.Second),
				FirstTokenAt:          t0.Add(6350 * time.Millisecond),
				LastTokenAt:           t0.Add(8500 * time.Millisecond),
				ActiveStreamMs:        2150,
				EstimatedOutputTokens: 420,
				LiveTokensPerSec:      58.4,
			},
		},
	}

	msgs := app.buildTimelineFromSnapshotWithState(sess, tl, protocol.DiffUpdatedPayload{}, client.StateSnapshot{})
	byKey := make(map[string]*timelineMessage, len(msgs))
	for _, m := range msgs {
		byKey[m.MsgKey] = m
	}

	// Segment 1 of multi-segment turn t1 must NOT carry duplicate TurnMetrics.
	seg1 := byKey["a1-seg1"]
	if seg1 == nil || seg1.TurnID != "t1" {
		t.Fatalf("expected a1-seg1 with TurnID=t1, got %+v", seg1)
	}
	if seg1.TurnMetrics != nil {
		t.Fatalf("multi-segment turn must not double-attach TurnMetrics to earlier segment: got %+v", seg1.TurnMetrics)
	}

	// Segment 2 (final assistant message of t1) carries exact completed TurnMetrics.
	seg2 := byKey["a1-seg2"]
	if seg2 == nil || seg2.TurnMetrics == nil {
		t.Fatalf("expected a1-seg2 to carry completed TurnMetrics; got %+v", seg2)
	}
	if seg2.TurnMetrics.IsLive || seg2.TurnMetrics.IsEstimated {
		t.Fatalf("expected exact completed TurnMetrics (IsLive=false, IsEstimated=false), got %+v", seg2.TurnMetrics)
	}
	if seg2.TurnMetrics.TotalTokens != 12840 || seg2.TurnMetrics.InputTokens != 9620 || seg2.TurnMetrics.OutputTokens != 2180 || seg2.TurnMetrics.ReasoningTokens != 440 || seg2.TurnMetrics.CachedTokens != 600 {
		t.Fatalf("unexpected completed token breakdown: %+v", seg2.TurnMetrics)
	}
	if seg2.TurnMetrics.TTFTMs != 420 || seg2.TurnMetrics.DurationMs != 4800 || seg2.TurnMetrics.TokensPerSec <= 0 {
		t.Fatalf("unexpected completed timing/speed metrics: %+v", seg2.TurnMetrics)
	}

	// Live streaming turn t2 carries live estimated TurnMetrics.
	liveMsg := byKey["a2-live"]
	if liveMsg == nil || liveMsg.TurnMetrics == nil {
		t.Fatalf("expected a2-live to carry live TurnMetrics; got %+v", liveMsg)
	}
	if !liveMsg.TurnMetrics.IsLive || !liveMsg.TurnMetrics.IsEstimated {
		t.Fatalf("expected live estimated TurnMetrics on a2-live, got %+v", liveMsg.TurnMetrics)
	}
	if liveMsg.TurnMetrics.TokensPerSec != 58.4 || liveMsg.TurnMetrics.TotalTokens != 420 || liveMsg.TurnMetrics.TTFTMs != 350 || liveMsg.TurnMetrics.DurationMs != 2500 {
		t.Fatalf("unexpected live TurnMetrics values: %+v", liveMsg.TurnMetrics)
	}

	// Unkeyed completed assistant message has nil TurnMetrics (no synthetic noise);
	// unkeyed live streaming assistant message gets fallback estimated tokens.
	unkeyedDone := byKey["a-unkeyed-done"]
	if unkeyedDone == nil || unkeyedDone.TurnMetrics != nil {
		t.Fatalf("unkeyed completed assistant message should not attach fallback TurnMetrics, got %+v", unkeyedDone)
	}
	unkeyedLive := byKey["a-unkeyed-live"]
	if unkeyedLive == nil || unkeyedLive.TurnMetrics == nil || !unkeyedLive.TurnMetrics.IsLive || !unkeyedLive.TurnMetrics.IsEstimated || unkeyedLive.TurnMetrics.TotalTokens <= 0 {
		t.Fatalf("expected fallback live TurnMetrics on unkeyed streaming assistant message, got %+v", unkeyedLive)
	}

	// 2. Pending synthetic assistant card (thought-only turn before first message delta)
	//    preserves TurnID and projects live TurnMetrics from tl.Turns[turnID].
	tlPending := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u3", Seq: 1, TurnID: "t3", Role: protocol.RoleUser, Content: "Think deeply", Timestamp: t0},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th3", Seq: 2, TurnID: "t3", Content: "Evaluating latency budget across transports.", Completed: false, Timestamp: t0.Add(200 * time.Millisecond)},
		},
		Turns: map[string]client.TurnSummary{
			"t3": {
				TurnID:                "t3",
				Completed:             false,
				StartedAt:             t0,
				FirstTokenAt:          t0.Add(200 * time.Millisecond),
				LastTokenAt:           t0.Add(1200 * time.Millisecond),
				ActiveStreamMs:        1000,
				EstimatedOutputTokens: 64,
				LiveTokensPerSec:      41.5,
			},
		},
	}
	pendingMsgs := app.buildTimelineFromSnapshotWithState(sess, tlPending, protocol.DiffUpdatedPayload{}, client.StateSnapshot{})
	if len(pendingMsgs) != 2 {
		t.Fatalf("expected 2 messages for pending thought turn, got %d", len(pendingMsgs))
	}
	pCard := pendingMsgs[1]
	if pCard.TurnID != "t3" || pCard.TurnMetrics == nil || !pCard.TurnMetrics.IsLive || pCard.TurnMetrics.TokensPerSec != 41.5 || pCard.TurnMetrics.DurationMs != 1200 {
		t.Fatalf("expected pending card to preserve TurnID=t3 and live TurnMetrics, got turnID=%q metrics=%+v", pCard.TurnID, pCard.TurnMetrics)
	}
}

func TestTimelineTurnMetricsFormattingBilingual(t *testing.T) {
	exact := &client.TurnMetrics{
		TokensPerSec:    78.4,
		TotalTokens:     12840,
		InputTokens:     9620,
		OutputTokens:    2180,
		ReasoningTokens: 440,
		CachedTokens:    600,
		DurationMs:      4820,
		TTFTMs:          410,
	}

	tipEn := formatTurnMetricsTooltip(exact, "en-US")
	for _, want := range []string{"Speed 78.4 tok/s", "Total 12.8K tok", "In 9.6K", "Out 2.2K", "Reason 440", "Cache 600", "Time 4.8s", "TTFT 410ms"} {
		if !strings.Contains(tipEn, want) {
			t.Errorf("en-US tooltip missing %q: %q", want, tipEn)
		}
	}
	if strings.Contains(tipEn, "Generating") || strings.Contains(tipEn, "Est.") {
		t.Errorf("exact completed tooltip should not contain live/estimated tags: %q", tipEn)
	}

	tipZh := formatTurnMetricsTooltip(exact, "zh-CN")
	for _, want := range []string{"吞吐 78.4 tok/s", "总计 1.28万 tok", "输入 9620", "输出 2180", "推理 440", "缓存 600", "耗时 4.8s", "首字 410ms"} {
		if !strings.Contains(tipZh, want) {
			t.Errorf("zh-CN tooltip missing %q: %q", want, tipZh)
		}
	}

	// Verify 亿 in zh-CN vs M in en-US and omitting zero fields.
	hugeSparse := &client.TurnMetrics{
		TokensPerSec: 142.0,
		TotalTokens:  125_000_000,
		InputTokens:  100_000_000,
		OutputTokens: 25_000_000,
		DurationMs:   12_000,
	}
	zhSparse := formatTurnMetricsTooltip(hugeSparse, "zh-CN")
	if !strings.Contains(zhSparse, "1.25亿 tok") || !strings.Contains(zhSparse, "输入 1亿") || !strings.Contains(zhSparse, "耗时 12s") {
		t.Errorf("zh-CN large token formatting unexpected: %q", zhSparse)
	}
	for _, forbid := range []string{"推理", "缓存", "首字"} {
		if strings.Contains(zhSparse, forbid) {
			t.Errorf("zero field %q must be omitted from zh-CN tooltip: %q", forbid, zhSparse)
		}
	}

	enSparse := formatTurnMetricsTooltip(hugeSparse, "en-US")
	if !strings.Contains(enSparse, "125M tok") || !strings.Contains(enSparse, "In 100M") || !strings.Contains(enSparse, "Time 12s") {
		t.Errorf("en-US large token formatting unexpected: %q", enSparse)
	}
	for _, forbid := range []string{"Reason", "Cache", "TTFT"} {
		if strings.Contains(enSparse, forbid) {
			t.Errorf("zero field %q must be omitted from en-US tooltip: %q", forbid, enSparse)
		}
	}

	// Live estimated vs completed estimated tags.
	liveEst := &client.TurnMetrics{
		TokensPerSec: 52.3,
		TotalTokens:  840,
		OutputTokens: 840,
		DurationMs:   1600,
		IsLive:       true,
		IsEstimated:  true,
	}
	if got := formatTurnMetricsTooltip(liveEst, "en-US"); !strings.Contains(got, "~52.3 tok/s") || !strings.Contains(got, "~840 tok") || !strings.Contains(got, "Generating") || strings.Contains(got, "Est.") {
		t.Errorf("en-US live estimated tooltip unexpected: %q", got)
	}
	if got := formatTurnMetricsTooltip(liveEst, "zh-CN"); !strings.Contains(got, "生成中") || strings.Contains(got, "估算") {
		t.Errorf("zh-CN live estimated tooltip unexpected: %q", got)
	}

	doneEst := *liveEst
	doneEst.IsLive = false
	if got := formatTurnMetricsTooltip(&doneEst, "en-US"); !strings.Contains(got, "Est.") || strings.Contains(got, "Generating") {
		t.Errorf("en-US completed estimated tooltip unexpected: %q", got)
	}
	if got := formatTurnMetricsTooltip(&doneEst, "zh-CN"); !strings.Contains(got, "估算") || strings.Contains(got, "生成中") {
		t.Errorf("zh-CN completed estimated tooltip unexpected: %q", got)
	}

	// CacheWriteTokens included in both tooltip and detail parts when non-zero.
	withCacheWrite := *exact
	withCacheWrite.CacheWriteTokens = 1450
	if got := formatTurnMetricsTooltip(&withCacheWrite, "en-US"); !strings.Contains(got, "Cache write 1.4K") {
		t.Errorf("en-US tooltip missing cache write: %q", got)
	}
	if got := formatTurnMetricsTooltip(&withCacheWrite, "zh-CN"); !strings.Contains(got, "缓存写入 1450") {
		t.Errorf("zh-CN tooltip missing cache write: %q", got)
	}
}

func TestBuildTurnMetricsDetailRowsBilingualAndSparse(t *testing.T) {
	full := &client.TurnMetrics{
		TokensPerSec:     78.4,
		TotalTokens:      14290,
		InputTokens:      9620,
		OutputTokens:     2180,
		ReasoningTokens:  440,
		CachedTokens:     600,
		CacheWriteTokens: 1450,
		DurationMs:       4820,
		TTFTMs:           410,
	}

	wantOrder := []string{"speed", "total", "input", "output", "reasoning", "cached", "cache_write", "duration", "ttft"}
	for _, loc := range []string{"en-US", "zh-CN"} {
		rows := buildTurnMetricsDetailRows(full, loc)
		if len(rows) != len(wantOrder) {
			t.Fatalf("%s: got %d detail rows, want %d: %+v", loc, len(rows), len(wantOrder), rows)
		}
		for i, key := range wantOrder {
			r := rows[i]
			if r.Key != key {
				t.Errorf("%s: row[%d].Key = %q, want %q", loc, i, r.Key, key)
			}
			if strings.TrimSpace(r.Label) == "" {
				t.Errorf("%s: row %q has empty Label", loc, key)
			}
			if strings.TrimSpace(r.Hint) == "" {
				t.Errorf("%s: row %q has empty Hint", loc, key)
			}
			if strings.TrimSpace(r.Value) == "" {
				t.Errorf("%s: row %q has empty Value", loc, key)
			}
			if (key == "speed") != r.UseTierColor {
				t.Errorf("%s: row %q UseTierColor = %v, want %v", loc, key, r.UseTierColor, key == "speed")
			}
		}
	}

	// Verify exact values for en-US vs zh-CN including CacheWriteTokens.
	enRows := buildTurnMetricsDetailRows(full, "en-US")
	if enRows[0].Label != "Speed" || enRows[0].Value != "78.4 tok/s" {
		t.Errorf("en-US speed row unexpected: %+v", enRows[0])
	}
	if enRows[6].Label != "Cache write" || enRows[6].Value != "1.4K tok" {
		t.Errorf("en-US cache_write row unexpected: %+v", enRows[6])
	}
	zhRows := buildTurnMetricsDetailRows(full, "zh-CN")
	if zhRows[0].Label != "吞吐速度" || zhRows[0].Value != "78.4 tok/s" {
		t.Errorf("zh-CN speed row unexpected: %+v", zhRows[0])
	}
	if zhRows[6].Label != "缓存写入" || zhRows[6].Value != "1450 tok" {
		t.Errorf("zh-CN cache_write row unexpected: %+v", zhRows[6])
	}

	// Sparse metrics: only TotalTokens non-zero still produces an expandable row; zero fields omitted.
	sparse := &client.TurnMetrics{TotalTokens: 512}
	sparseRows := buildTurnMetricsDetailRows(sparse, "en-US")
	if len(sparseRows) != 1 || sparseRows[0].Key != "total" || sparseRows[0].Value != "512 tok" {
		t.Fatalf("expected single total row for sparse metrics, got %+v", sparseRows)
	}
	if nilRows := buildTurnMetricsDetailRows(nil, "en-US"); len(nilRows) != 0 {
		t.Fatalf("expected nil/empty rows for nil metrics, got %+v", nilRows)
	}
}

func TestTimelineTurnMetricsHeadlessRenderToggleLocaleAndReactiveHygiene(t *testing.T) {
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
	th.PendingApproval = nil
	th.Status = protocol.SessionRunning
	th.Messages = []*timelineMessage{
		{
			ID:      301,
			MsgKey:  "tm-u1",
			Role:    protocol.RoleUser,
			Content: "Show completed and live throughput metrics.",
			Done:    true,
		},
		{
			ID:      302,
			MsgKey:  "tm-a1",
			TurnID:  "turn-done",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Content: "Completed reply with exact token usage.",
			Done:    true,
			TurnMetrics: &client.TurnMetrics{
				TokensPerSec:     78.4,
				TotalTokens:      12840,
				InputTokens:      9620,
				OutputTokens:     2180,
				ReasoningTokens:  440,
				CachedTokens:     600,
				CacheWriteTokens: 1450,
				DurationMs:       4820,
				ActiveStreamMs:   3340,
				TTFTMs:           410,
			},
		},
		{
			ID:      303,
			MsgKey:  "tm-a2",
			TurnID:  "turn-live",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessCodex,
			Content: "Streaming second reply in real time...",
			Done:    false,
			TurnMetrics: &client.TurnMetrics{
				TokensPerSec:   48.2,
				TotalTokens:    840,
				OutputTokens:   840,
				DurationMs:     1450,
				ActiveStreamMs: 1450,
				TTFTMs:         320,
				IsLive:         true,
				IsEstimated:    true,
			},
		},
	}
	app.planSteps = nil

	tt := ui.NewTesterWith(app.View, 1380, 900, ui.TesterOptions{Now: baseNow})

	hasExactText := func(target string) bool {
		for _, txt := range tt.Texts() {
			if txt == target {
				return true
			}
		}
		return false
	}

	// 1. Both completed exact and live estimated metrics render cleanly as pure
	//    borderless throughput · total-duration text buttons without trailing
	//    "Generating" or "Est." pill badges, keeping token totals hidden until expanded.
	for _, want := range []string{"78.4 tok/s", "4.8s", "~48.2 tok/s", "1.4s"} {
		if !tt.HasText(want) {
			t.Fatalf("missing expected turn metrics text %q; texts=%v", want, tt.Texts())
		}
	}
	for _, hidden := range []string{"12.8K tok", "~840 tok"} {
		if tt.HasText(hidden) {
			t.Fatalf("collapsed turn metrics must show duration instead of token total %q; texts=%v", hidden, tt.Texts())
		}
	}
	if hasExactText("Generating") || hasExactText("Est.") {
		t.Fatalf("turn metrics must not render trailing 'Generating' or 'Est.' pill badges; texts=%v", tt.Texts())
	}

	// 2. Headless rendering is strictly deterministic with zero animation frame spin.
	if tt.FrameRequested() {
		t.Fatal("headless turn metrics render must not schedule infinite animation frames")
	}
	snapBefore := cloneRGBA(tt.Image())
	tt.Advance(240 * time.Millisecond)
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatal("headless turn metrics must remain idle after clock advance")
	}
	if !imageRGBAEqual(snapBefore, tt.Image()) {
		t.Fatal("expected deterministic static painting in headless mode")
	}

	// 3. Click completed turn metrics button to toggle inline breakdown strip open & closed,
	//    preserving Vim NORMAL mode and IME off.
	doneLabel := "78.4 tok/s · 4.8s"
	acc, ok := tt.AccessByRole(ui.RoleButton, doneLabel)
	if !ok {
		t.Fatalf("missing RoleButton %q; access=%+v", doneLabel, tt.AccessAll())
	}
	if acc.Expanded {
		t.Fatal("expected turn metrics breakdown collapsed by default")
	}
	if tt.HasText("New prompt & context sent to model") {
		t.Fatal("inline breakdown card must stay hidden before clicking")
	}

	tt.ClickAt(ui.Point{X: acc.Bounds.X + acc.Bounds.W/2, Y: acc.Bounds.Y + acc.Bounds.H/2})
	for _, want := range []string{
		"Speed", "Average output rate while streaming",
		"Total", "All tokens consumed in this turn", "12.8K tok",
		"Input", "New prompt & context sent to model", "9.6K tok",
		"Output", "Visible reply tokens generated", "2.2K tok",
		"Reasoning", "Internal thinking tokens used", "440 tok",
		"Cache read", "Reused prompt cache (lower cost)", "600 tok",
		"Cache write", "Saved to prompt cache for later turns", "1.4K tok",
		"Duration", "Total elapsed time for this turn", "4.8s",
		"TTFT", "Wait time before the first token", "410ms",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expanded inline breakdown card missing %q; texts=%v", want, tt.Texts())
		}
	}
	if tt.HasText("~840 tok") {
		t.Fatalf("collapsed live turn metrics must keep '~840 tok' hidden until expanded; texts=%v", tt.Texts())
	}
	if tt.HasText("Estimated from text length (exact usage unavailable)") {
		t.Fatal("exact completed turn must not show estimated footer note")
	}
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().InputMethodEnabled() {
		t.Fatalf("clicking turn metrics must preserve Vim NORMAL mode and IME off; mode=%s ime=%v",
			app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}

	// Expand the estimated live turn as well and verify its token breakdown & estimated note render.
	if _, legacyFound := tt.AccessByRole(ui.RoleButton, "~48.2 tok/s · 1.4s · Generating"); legacyFound {
		t.Fatal("live turn metrics button must not append ' · Generating' to its accessible label")
	}
	liveAcc, ok := tt.AccessByRole(ui.RoleButton, "~48.2 tok/s · 1.4s")
	if !ok {
		t.Fatalf("missing live RoleButton '~48.2 tok/s · 1.4s'; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: liveAcc.Bounds.X + liveAcc.Bounds.W/2, Y: liveAcc.Bounds.Y + liveAcc.Bounds.H/2})
	if !tt.HasText("~840 tok") {
		t.Fatalf("expanded live turn card missing '~840 tok' breakdown row; texts=%v", tt.Texts())
	}
	if !tt.HasText("Estimated from text length (exact usage unavailable)") {
		t.Fatalf("expanded estimated turn card missing estimated footer note; texts=%v", tt.Texts())
	}

	// Switch to zh-CN while expanded -> readout, structured labels, explanations & estimated note localize immediately.
	app.localeOverride = "zh-CN"
	app.notifyAll()
	tt.Frame()
	for _, want := range []string{
		"78.4 tok/s", "4.8s", "1.28万 tok", "~48.2 tok/s", "1.4s", "~840 tok",
		"吞吐速度", "生成期间的平均输出速率",
		"本轮总计", "本轮请求消耗的全部 Token",
		"新增输入", "本次新发送的提示与上下文", "9620 tok",
		"模型输出", "模型生成的可见回复内容", "2180 tok",
		"深度推理", "内部思考过程消耗的 Token", "440 tok",
		"缓存命中", "复用历史上下文缓存（成本更低）", "600 tok",
		"缓存写入", "写入上下文缓存供后续轮次复用", "1450 tok",
		"总耗时", "本轮从发起到完成的全部时间",
		"首字延迟", "发出请求到收到首个字的时间", "410ms",
		"引擎未上报精确用量，当前数值按文本长度估算",
	} {
		if !tt.HasText(want) {
			t.Fatalf("zh-CN turn metrics missing %q; texts=%v", want, tt.Texts())
		}
	}
	if hasExactText("生成中") || hasExactText("估算") {
		t.Fatalf("zh-CN turn metrics must not render trailing '生成中' or '估算' pill badges; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "~48.2 tok/s · 1.4s"); !ok {
		t.Fatalf("missing zh-CN live RoleButton '~48.2 tok/s · 1.4s'; access=%+v", tt.AccessAll())
	}

	// Click again to collapse completed turn card in zh-CN.
	zhAcc, ok := tt.AccessByRole(ui.RoleButton, "78.4 tok/s · 4.8s")
	if !ok {
		t.Fatalf("missing zh-CN RoleButton '78.4 tok/s · 4.8s'; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: zhAcc.Bounds.X + zhAcc.Bounds.W/2, Y: zhAcc.Bounds.Y + zhAcc.Bounds.H/2})
	if tt.HasText("本次新发送的提示与上下文") || tt.HasText("1.28万 tok") {
		t.Fatal("expected zh-CN inline breakdown and token total collapsed after second click")
	}

	// Flip through light theme & back to en-US to verify clean reactive rebuilds.
	app.selectThemeByName("Dusk Light")
	app.localeOverride = "en-US"
	app.notifyAll()
	tt.Frame()
	if !tt.HasText("4.8s") || !tt.HasText("~48.2 tok/s") || !tt.HasText("1.4s") || !tt.HasText("~840 tok") || tt.HasText("12.8K tok") || hasExactText("Generating") {
		t.Fatalf("expected en-US borderless throughput/duration metrics (completed collapsed, live expanded) after theme/locale flip; texts=%v", tt.Texts())
	}

	// 4. Zero reactive hygiene violations.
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

func TestTimelineTurnMetricsLivePulseAndReduceMotion(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// Real desktop mode (Headless: false): live turn schedules capped 15fps frames
	// and stops scheduling as soon as IsLive transitions to false.
	app := New(Options{Headless: false, InitialLocale: "en-US"})
	defer app.Close()
	th := app.activeThread()
	th.PendingApproval = nil
	th.Status = protocol.SessionIdle
	liveMsg := &timelineMessage{
		ID:      401,
		MsgKey:  "tm-pulse",
		TurnID:  "turn-pulse",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessOMP,
		Content: "Streaming token burst.",
		Done:    true,
		TurnMetrics: &client.TurnMetrics{
			TokensPerSec: 88.0,
			TotalTokens:  520,
			OutputTokens: 520,
			IsLive:       true,
			IsEstimated:  true,
		},
	}
	th.Messages = []*timelineMessage{
		{ID: 400, MsgKey: "tm-pulse-u", Role: protocol.RoleUser, Content: "Pulse test", Done: true},
		liveMsg,
	}
	app.planSteps = nil

	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if !tt.FrameRequested() && tt.Timers() == 0 {
		t.Fatal("expected live turn metrics gauge in non-headless mode to schedule capped 15fps animation frames")
	}
	liveImgA := cloneRGBA(tt.Image())
	tt.Advance(350 * time.Millisecond)
	liveImgB := cloneRGBA(tt.Image())
	if imageRGBAEqual(liveImgA, liveImgB) {
		t.Fatal("expected live turn metrics gauge to animate leading bar smoothly when clock advances")
	}

	// Stop live streaming -> must stop scheduling frames and remain static.
	liveMsg.TurnMetrics.IsLive = false
	liveMsg.TurnMetrics.IsEstimated = false
	app.notifyTimeline()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if tt.FrameRequested() || tt.Timers() > 0 {
		t.Fatalf("expected completed turn metrics gauge to stop scheduling frames, got frameReq=%v timers=%d",
			tt.FrameRequested(), tt.Timers())
	}
	doneImgA := cloneRGBA(tt.Image())
	tt.Advance(350 * time.Millisecond)
	tt.Frame()
	if !imageRGBAEqual(doneImgA, tt.Image()) {
		t.Fatal("expected completed turn metrics gauge to render statically without drift")
	}

	// ReduceMotion: live turn must NOT schedule animation frames or drift.
	appRM := New(Options{Headless: false, InitialLocale: "en-US"})
	defer appRM.Close()
	thRM := appRM.activeThread()
	thRM.PendingApproval = nil
	thRM.Status = protocol.SessionIdle
	thRM.Messages = []*timelineMessage{
		{ID: 410, MsgKey: "tm-rm-u", Role: protocol.RoleUser, Content: "ReduceMotion pulse test", Done: true},
		{
			ID:      411,
			MsgKey:  "tm-rm-a",
			TurnID:  "turn-rm",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Content: "Streaming token burst under ReduceMotion.",
			Done:    true,
			TurnMetrics: &client.TurnMetrics{
				TokensPerSec: 88.0,
				TotalTokens:  520,
				OutputTokens: 520,
				IsLive:       true,
				IsEstimated:  true,
			},
		},
	}
	appRM.planSteps = nil
	ttRM := ui.NewTesterWith(appRM.View, 1280, 760, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences: ui.Preferences{
			ReduceMotion: true,
		},
	})
	ttRM.Advance(300 * time.Millisecond)
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatalf("expected ReduceMotion live turn metrics gauge to render statically without frame requests; frameReq=%v timers=%d",
			ttRM.FrameRequested(), ttRM.Timers())
	}
	rmImgA := cloneRGBA(ttRM.Image())
	ttRM.Advance(350 * time.Millisecond)
	ttRM.Frame()
	if !imageRGBAEqual(rmImgA, ttRM.Image()) {
		t.Fatal("expected ReduceMotion live turn metrics gauge to stay static across clock advances")
	}
}

func TestTimelineTurnMetricsWCAGAAContrastAllBuiltinThemes(t *testing.T) {
	const minAA = 4.5
	for _, spec := range BuiltinThemes() {
		u := spec.UI
		tok := spec.Tokens
		fastCol := ThroughputTierColor(spec, client.ThroughputTierFast)
		steadyCol := ThroughputTierColor(spec, client.ThroughputTierSteady)
		slowCol := ThroughputTierColor(spec, client.ThroughputTierSlow)

		checks := []struct {
			name string
			fg   style.Color
			bg   style.Color
		}{
			{"Fast/Background", fastCol, u.Background},
			{"Fast/CardBg", fastCol, tok.CardBg},
			{"Fast/TrayBg", fastCol, tok.TrayBg},
			{"Fast/SurfaceHover", fastCol, u.SurfaceHover},
			{"Steady/Background", steadyCol, u.Background},
			{"Steady/CardBg", steadyCol, tok.CardBg},
			{"Steady/TrayBg", steadyCol, tok.TrayBg},
			{"Steady/SurfaceHover", steadyCol, u.SurfaceHover},
			{"Slow/Background", slowCol, u.Background},
			{"Slow/CardBg", slowCol, tok.CardBg},
			{"Slow/TrayBg", slowCol, tok.TrayBg},
			{"Slow/SurfaceHover", slowCol, u.SurfaceHover},
			{"LivePill/Background", tok.StatusWorking, BlendOver(tok.StatusWorking.Alpha(0.14), u.Background)},
			{"LivePill/CardBg", tok.StatusWorking, BlendOver(tok.StatusWorking.Alpha(0.14), tok.CardBg)},
			{"EstimatedPill/TrayBg", u.TextMuted, tok.TrayBg},
			{"DetailLabel/TrayBg", u.Text, tok.TrayBg},
			{"DetailText/TrayBg", u.TextMuted, tok.TrayBg},
		}
		for _, chk := range checks {
			if ratio := ContrastRatio(chk.fg, chk.bg); ratio < minAA {
				t.Errorf("theme %q %s failed WCAG AA: %.2f:1 < %.1f:1", spec.Name, chk.name, ratio, minAA)
			}
		}
	}
}

func TestTimelineTurnMetricsLivePillSpinnerWhenTokensPerSecZero(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// 1. Live mode (Headless: false) with TokensPerSec == 0 and IsLive == true
	//    (with th.Status = SessionIdle and Done = true so the bottom timeline
	//    live-status row is unmounted): turn metrics renders only the clean
	//    borderless "~128 tok" text button with NO "生成中" pill, NO spinner,
	//    and ZERO scheduled animation frames (live status moved to timeline bottom).
	app := New(Options{Headless: false, InitialLocale: "zh-CN"})
	defer app.Close()
	th := app.activeThread()
	th.PendingApproval = nil
	th.Status = protocol.SessionIdle
	liveMsg := &timelineMessage{
		ID:      451,
		MsgKey:  "tm-zero-tps",
		TurnID:  "turn-zero-tps",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessOMP,
		Content: "正在流式输出首块内容。",
		Done:    true,
		TurnMetrics: &client.TurnMetrics{
			TokensPerSec: 0,
			TotalTokens:  128,
			OutputTokens: 128,
			IsLive:       true,
			IsEstimated:  true,
		},
	}
	th.Messages = []*timelineMessage{
		{ID: 450, MsgKey: "tm-zero-tps-u", Role: protocol.RoleUser, Content: "测试无尾部加载动画", Done: true},
		liveMsg,
	}
	app.planSteps = nil

	tt := ui.NewTesterWith(app.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if !tt.HasText("~128 tok") {
		t.Fatalf("expected '~128 tok' text button rendered; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "~128 tok"); !ok {
		t.Fatalf("expected RoleButton '~128 tok'; access=%+v", tt.AccessAll())
	}
	if tt.HasText("生成中") || tt.HasText("估算") {
		t.Fatalf("turn metrics must not render '生成中' or '估算' pill; texts=%v", tt.Texts())
	}
	if tt.HasText("tok/s") {
		t.Fatalf("expected no tok/s readout when TokensPerSec==0; texts=%v", tt.Texts())
	}
	if tt.FrameRequested() || tt.Timers() > 0 {
		t.Fatalf("expected 0 animation frames/timers in turn metrics when TokensPerSec==0 (live spinner moved to timeline bottom); frameReq=%v timers=%d",
			tt.FrameRequested(), tt.Timers())
	}
	imgA := cloneRGBA(tt.Image())
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	imgB := cloneRGBA(tt.Image())
	if !imageRGBAEqual(imgA, imgB) {
		t.Fatal("expected static deterministic rendering in turn metrics when TokensPerSec==0")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("outside store writes: %v", sw)
	}

	// 2. ReduceMotion (even with Headless: false): also renders clean "~128 tok"
	//    without "生成中" pill, zero frames scheduled, and deterministic static pixels.
	appRM := New(Options{Headless: false, InitialLocale: "zh-CN"})
	defer appRM.Close()
	thRM := appRM.activeThread()
	thRM.PendingApproval = nil
	thRM.Status = protocol.SessionIdle
	thRM.Messages = []*timelineMessage{
		{ID: 460, MsgKey: "tm-zero-tps-rm-u", Role: protocol.RoleUser, Content: "ReduceMotion check", Done: true},
		{
			ID:      461,
			MsgKey:  "tm-zero-tps-rm-a",
			TurnID:  "turn-zero-tps-rm",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Content: "低动效模式输出。",
			Done:    true,
			TurnMetrics: &client.TurnMetrics{
				TokensPerSec: 0,
				TotalTokens:  128,
				OutputTokens: 128,
				IsLive:       true,
				IsEstimated:  true,
			},
		},
	}
	appRM.planSteps = nil
	ttRM := ui.NewTesterWith(appRM.View, 1280, 760, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	if !ttRM.HasText("~128 tok") {
		t.Fatalf("expected '~128 tok' under ReduceMotion; texts=%v", ttRM.Texts())
	}
	if ttRM.HasText("生成中") || ttRM.HasText("估算") {
		t.Fatalf("turn metrics must not render '生成中' or '估算' pill under ReduceMotion; texts=%v", ttRM.Texts())
	}
	ttRM.Advance(300 * time.Millisecond)
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatalf("expected 0 frames/timers under ReduceMotion; frameReq=%v timers=%d", ttRM.FrameRequested(), ttRM.Timers())
	}
	rmImgA := cloneRGBA(ttRM.Image())
	ttRM.Advance(350 * time.Millisecond)
	ttRM.Frame()
	if !imageRGBAEqual(rmImgA, ttRM.Image()) {
		t.Fatal("expected static deterministic rendering under ReduceMotion")
	}
}

func TestReconcileTimelineMessagesPendingToFirstDeltaAndMultiSegment(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	sess := protocol.Session{
		ID:        "sess-pending-reconcile",
		Harness:   protocol.HarnessOMP,
		Status:    protocol.SessionRunning,
		UpdatedAt: t0,
	}

	// Phase 1: Pending turn with streaming thought before first message.delta.
	tlPending := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u-turn1", Seq: 1, TurnID: "t-live", Role: protocol.RoleUser, Content: "Explain anti-jitter architecture", Timestamp: t0},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-live", Seq: 2, TurnID: "t-live", Content: "Inspecting virtual list height cache", Completed: false, Timestamp: t0.Add(100 * time.Millisecond)},
		},
	}
	pendingMsgs := app.buildTimelineFromSnapshotWithState(sess, tlPending, protocol.DiffUpdatedPayload{}, client.StateSnapshot{})
	if len(pendingMsgs) != 2 {
		t.Fatalf("expected 2 messages (user + pending assistant), got %d", len(pendingMsgs))
	}
	pendingPtr := pendingMsgs[1]
	pendingID := pendingPtr.ID
	if !strings.HasPrefix(pendingPtr.MsgKey, "turn-pending-") {
		t.Fatalf("expected turn-pending-* MsgKey on placeholder, got %q", pendingPtr.MsgKey)
	}
	prevIDs := []int{pendingMsgs[0].ID, pendingMsgs[1].ID}

	// Phase 2: First message.delta arrives ("a-live-seg1").
	tlFirstDelta := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u-turn1", Seq: 1, TurnID: "t-live", Role: protocol.RoleUser, Content: "Explain anti-jitter architecture", Timestamp: t0},
			{ID: "a-live-seg1", Seq: 3, TurnID: "t-live", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "First token chunk", Streaming: true, Timestamp: t0.Add(300 * time.Millisecond)},
		},
		Thoughts: []client.ThoughtBlock{
			{ThoughtID: "th-live", Seq: 2, TurnID: "t-live", Content: "Inspecting virtual list height cache", DurationMs: 200, Completed: true, Timestamp: t0.Add(100 * time.Millisecond)},
		},
	}
	delta1Msgs := app.buildTimelineFromSnapshotWithState(sess, tlFirstDelta, protocol.DiffUpdatedPayload{}, client.StateSnapshot{})
	reconcileTimelineMessages(pendingMsgs, delta1Msgs)

	if len(delta1Msgs) != 2 {
		t.Fatalf("expected 2 messages after first delta, got %d", len(delta1Msgs))
	}
	if delta1Msgs[1] != pendingPtr {
		t.Fatalf("expected first assistant segment to reuse pending *timelineMessage pointer (%p != %p)", delta1Msgs[1], pendingPtr)
	}
	if delta1Msgs[1].ID != pendingID {
		t.Fatalf("expected first assistant segment to preserve pending row ID %d, got %d", pendingID, delta1Msgs[1].ID)
	}
	if delta1Msgs[1].MsgKey != "a-live-seg1" {
		t.Fatalf("expected MsgKey to update to real message ID 'a-live-seg1', got %q", delta1Msgs[1].MsgKey)
	}
	if !timelineMessageIDsMatch(prevIDs, delta1Msgs) {
		t.Fatalf("expected timelineMessageIDsMatch=true across pending -> first message.delta; prevIDs=%v", prevIDs)
	}

	// Phase 3: Subsequent delta + 2nd assistant segment in the same turn ("a-live-seg2") + completion.
	sess.Status = protocol.SessionIdle
	tlMultiDone := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u-turn1", Seq: 1, TurnID: "t-live", Role: protocol.RoleUser, Content: "Explain anti-jitter architecture", Timestamp: t0},
			{ID: "a-live-seg1", Seq: 3, TurnID: "t-live", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "First segment completed.", Streaming: false, Timestamp: t0.Add(300 * time.Millisecond)},
			{ID: "a-live-seg2", Seq: 4, TurnID: "t-live", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Second segment completed.", Streaming: false, Timestamp: t0.Add(900 * time.Millisecond)},
		},
		Thoughts: tlFirstDelta.Thoughts,
	}
	doneMsgs := app.buildTimelineFromSnapshotWithState(sess, tlMultiDone, protocol.DiffUpdatedPayload{}, client.StateSnapshot{})
	reconcileTimelineMessages(delta1Msgs, doneMsgs)

	if len(doneMsgs) != 3 {
		t.Fatalf("expected 3 messages for multi-segment turn, got %d", len(doneMsgs))
	}
	if doneMsgs[1] != pendingPtr || doneMsgs[1].ID != pendingID || doneMsgs[1].MsgKey != "a-live-seg1" {
		t.Fatalf("expected segment 1 to retain adopted ID=%d and pointer across MsgKey reconciliation, got ptr=%p id=%d key=%q",
			pendingID, doneMsgs[1], doneMsgs[1].ID, doneMsgs[1].MsgKey)
	}
	if doneMsgs[2] == pendingPtr || doneMsgs[2].ID == pendingID || doneMsgs[2].MsgKey != "a-live-seg2" {
		t.Fatalf("expected segment 2 to keep distinct pointer and ID != %d with MsgKey='a-live-seg2', got ptr=%p id=%d key=%q",
			pendingID, doneMsgs[2], doneMsgs[2].ID, doneMsgs[2].MsgKey)
	}
}

func TestTimelineTurnMetricsInPlaceStreamingReservedFooterAndMarkdownDashPipe(t *testing.T) {
	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	app := New(Options{Headless: false, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	th.PendingApproval = nil
	th.Status = protocol.SessionRunning
	th.ContextUsage = client.BuildContextWindowUsage(12000, 200000, "claude-sonnet-4-5", true, true)
	liveMsg := &timelineMessage{
		ID:          701,
		MsgKey:      "a-stream-jitter",
		TurnID:      "turn-stream-jitter",
		Role:        protocol.RoleAssistant,
		Harness:     protocol.HarnessOMP,
		Content:     "Here is a bulleted stream:\n- first item\n- second item",
		Done:        false,
		TurnMetrics: nil, // Before first token metrics arrive -> reserved asst-footer-slot must hold height.
	}
	th.Messages = []*timelineMessage{
		{ID: 700, MsgKey: "u-stream-jitter", Role: protocol.RoleUser, Content: "Stream bullet list with pipe", Done: true},
		liveMsg,
	}
	app.planSteps = nil
	app.notifyTimelineList()
	app.notifyTimeline()
	app.notifyComposer()

	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Now: baseNow})
	// Advance clock so markdown.Stream reveals the initial bulleted text.
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("first item") {
		t.Fatalf("expected streamed bullet text visible before pipe token; texts=%v", tt.Texts())
	}

	statusBeforeMetrics, ok := tt.AccessByRole(ui.RoleStatus, "Generating reply")
	if !ok {
		t.Fatalf("expected bottom RoleStatus 'Generating reply'; access=%+v", tt.AccessAll())
	}

	// 1. Reserved live footer height (assistantMetaRowH): mounting turn-metrics-btn on first
	//    token metrics arrival must cause a 0px vertical jump in the row below it.
	liveMsg.TurnMetrics = &client.TurnMetrics{
		TokensPerSec:   44.2,
		TotalTokens:    16,
		OutputTokens:   16,
		DurationMs:     360,
		ActiveStreamMs: 360,
		IsLive:         true,
		IsEstimated:    true,
	}
	app.notifyTimeline()
	tt.Frame()

	statusAfterMetrics, ok := tt.AccessByRole(ui.RoleStatus, "Generating reply")
	if !ok {
		t.Fatalf("expected bottom RoleStatus 'Generating reply' after TurnMetrics mounted; access=%+v", tt.AccessAll())
	}
	if dy := statusAfterMetrics.Bounds.Y - statusBeforeMetrics.Bounds.Y; dy < -0.5 || dy > 0.5 {
		t.Fatalf("expected 0px vertical jump when live TurnMetrics replaces reserved footer slot, got dy=%.2f (before=%.2f after=%.2f)",
			dy, statusBeforeMetrics.Bounds.Y, statusAfterMetrics.Bounds.Y)
	}

	// 2. Live streaming TurnMetrics & ComposerContextBar updates mutate text/gauge/tier in-place
	//    without destroying or recreating UI subtrees (Stats().Made unchanged).
	madeBeforeDeltas := tt.Stats().Made
	streamSteps := []struct {
		tps      float64
		tok      int64
		durMs    int64
		usedCtx  int64
		wantTPS  string
		wantDur  string
		wantRead string
	}{
		{58.6, 140, 1800, 12140, "~58.6 tok/s", "1.8s", "~6.1%"},
		{96.4, 380, 4500, 12800, "~96.4 tok/s", "4.5s", "~6.4%"},
		{112.8, 640, 12000, 13400, "~113 tok/s", "12s", "~6.7%"},
	}
	for _, step := range streamSteps {
		liveMsg.TurnMetrics.TokensPerSec = step.tps
		liveMsg.TurnMetrics.TotalTokens = step.tok
		liveMsg.TurnMetrics.OutputTokens = step.tok
		liveMsg.TurnMetrics.DurationMs = step.durMs
		th.ContextUsage = client.BuildContextWindowUsage(step.usedCtx, 200000, "claude-sonnet-4-5", true, true)
		app.notifyTimeline()
		app.notifyComposer()
		tt.Frame()

		if !tt.HasText(step.wantTPS) || !tt.HasText(step.wantDur) || !tt.HasText(step.wantRead) {
			t.Fatalf("missing updated in-place metrics (%q / %q / %q); texts=%v",
				step.wantTPS, step.wantDur, step.wantRead, tt.Texts())
		}
	}
	if gotMade := tt.Stats().Made; gotMade != madeBeforeDeltas {
		t.Fatalf("expected 0 UI nodes recreated across live TurnMetrics & ContextBar deltas, made before=%d after=%d",
			madeBeforeDeltas, gotMade)
	}

	// 3. Streaming "|" after "-" mid-stream must NOT destroy markdown.Stream or collapse
	//    the assistant reply height to 0px on the frame the pipe arrives.
	yBeforePipe := statusAfterMetrics.Bounds.Y
	liveMsg.Content += " with inline `a | b` pipe syntax"
	app.notifyTimeline()
	tt.Frame() // Immediate frame without clock advance: destroyed markdown.Stream would reset shown=0 (0px height).

	statusAfterPipe, ok := tt.AccessByRole(ui.RoleStatus, "Generating reply")
	if !ok {
		t.Fatalf("expected bottom RoleStatus 'Generating reply' after pipe token; access=%+v", tt.AccessAll())
	}
	if statusAfterPipe.Bounds.Y < yBeforePipe-1 {
		t.Fatalf("streaming '|' after '-' collapsed assistant reply height (bottom status Y dropped from %.2f to %.2f)",
			yBeforePipe, statusAfterPipe.Bounds.Y)
	}
	if !tt.HasText("first item") {
		t.Fatalf("expected previously revealed markdown text preserved when '|' arrives mid-stream; texts=%v", tt.Texts())
	}

	// 4. Zero reactive hygiene violations.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("outside store writes: %v", sw)
	}
}
