package client

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestEstimateTokenUnitsStrictAdditivityAndCJK(t *testing.T) {
	text := "Hello world! 实现 token 吞吐计速与总量计数，支持万/亿单位。func main() {}"
	wholeUnits := EstimateTokenUnits(text)
	if wholeUnits <= 0 {
		t.Fatalf("expected positive token units, got %d", wholeUnits)
	}

	var splitUnits int64
	for _, r := range text {
		splitUnits += EstimateTokenUnits(string(r))
	}
	if wholeUnits != splitUnits {
		t.Fatalf("token units not additive across single-rune chunks: whole=%d split=%d", wholeUnits, splitUnits)
	}

	// CJK runes carry heavier weight (~1.5 runes/tok) than ASCII letters (~4 chars/tok).
	cjkTok := EstimateTextTokens("这是一段用于校验中文分词估算权重的测试文本内容")
	asciiTok := EstimateTextTokens("abcdefghijklmnopqrstuvwxyz")
	if cjkTok <= asciiTok {
		t.Fatalf("expected 23 CJK runes (%d tok) > 26 ASCII letters (%d tok)", cjkTok, asciiTok)
	}
}

func TestProjectionLiveStreamingAndToolPauseExclusion(t *testing.T) {
	ps := newProjectionStore()
	base := time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)

	emit := func(seq uint64, typ protocol.EventType, turnID string, ts time.Time, payload any) {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", typ, err)
		}
		ps.applyEvent("host-1", protocol.EventEnvelope{
			Seq:       seq,
			SessionID: "sess-1",
			TurnID:    turnID,
			Type:      typ,
			Timestamp: ts,
			Payload:   raw,
		})
	}

	emit(1, protocol.EventSessionCreated, "", base, protocol.Session{
		ID:      "sess-1",
		HostID:  "host-1",
		Harness: protocol.HarnessOMP,
		Status:  protocol.SessionRunning,
	})
	emit(2, protocol.EventTurnStarted, "turn-1", base, protocol.TurnStartedPayload{
		TurnID:  "turn-1",
		Prompt:  "Explain throughput",
		Harness: protocol.HarnessOMP,
	})
	// First chunk arrives 500ms after turn start (TTFT = 500ms).
	// Each chunk has 40 ASCII letters = 1000 units = 10 tokens.
	chunk := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	emit(3, protocol.EventMessageDelta, "turn-1", base.Add(500*time.Millisecond), protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     chunk,
	})
	emit(4, protocol.EventMessageDelta, "turn-1", base.Add(1000*time.Millisecond), protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     chunk,
	})
	emit(5, protocol.EventMessageDelta, "turn-1", base.Add(1500*time.Millisecond), protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     chunk,
	})

	snapLive := ps.snapshot(nil)
	tlLive := snapLive.Timelines["sess-1"]
	if tlLive == nil {
		t.Fatalf("expected timeline for sess-1")
	}
	itemsLive := BuildInterleavedTimeline(tlLive, protocol.HarnessOMP, nil, true)
	var asstLive *TimelineRenderItem
	for i := range itemsLive {
		if itemsLive[i].Kind == TimelineKindAssistantTurn {
			asstLive = &itemsLive[i]
		}
	}
	if asstLive == nil || asstLive.TurnMetrics == nil {
		t.Fatalf("expected live TurnMetrics on streaming assistant turn")
	}
	if !asstLive.TurnMetrics.IsLive || !asstLive.TurnMetrics.IsEstimated {
		t.Fatalf("expected IsLive=true IsEstimated=true, got %+v", asstLive.TurnMetrics)
	}
	if asstLive.TurnMetrics.TotalTokens != 30 {
		t.Fatalf("expected 30 live estimated tokens, got %d", asstLive.TurnMetrics.TotalTokens)
	}
	// 20 tokens emitted across 1.0s interval (0.5s -> 1.5s) => ~20.0 tok/s.
	if math.Abs(asstLive.TurnMetrics.TokensPerSec-20.0) > 0.5 {
		t.Fatalf("expected live tok/s near 20.0, got %.2f", asstLive.TurnMetrics.TokensPerSec)
	}
	if asstLive.TurnMetrics.TTFTMs != 500 {
		t.Fatalf("expected TTFTMs=500, got %d", asstLive.TurnMetrics.TTFTMs)
	}
	// Live DurationMs measures wall-clock elapsed time since user sent the message (0 -> 1500ms),
	// including the 500ms TTFT rather than only ActiveStreamMs (1000ms).
	if asstLive.TurnMetrics.DurationMs != 1500 {
		t.Fatalf("expected live wall DurationMs=1500, got %d", asstLive.TurnMetrics.DurationMs)
	}

	// Simulate an 18-second tool call pause in the middle of the turn.
	emit(6, protocol.EventToolCallStarted, "turn-1", base.Add(2*time.Second), protocol.ToolCallPayload{
		ToolCallID: "tc-1",
		Name:       "bash",
		Kind:       "execute",
		Status:     "running",
	})
	emit(7, protocol.EventToolCallUpdated, "turn-1", base.Add(20*time.Second), protocol.ToolCallUpdatePayload{
		ToolCallID: "tc-1",
		Status:     "done",
	})
	snapMidTool := ps.snapshot(nil)
	itemsMidTool := BuildInterleavedTimeline(snapMidTool.Timelines["sess-1"], protocol.HarnessOMP, nil, true)
	var asstMidTool *TimelineRenderItem
	for i := range itemsMidTool {
		if itemsMidTool[i].Kind == TimelineKindAssistantTurn {
			asstMidTool = &itemsMidTool[i]
		}
	}
	if asstMidTool == nil || asstMidTool.TurnMetrics == nil || asstMidTool.TurnMetrics.DurationMs != 20000 {
		t.Fatalf("expected live DurationMs to track tool activity wall time 20000ms, got %+v", asstMidTool)
	}
	// Stream 2 more chunks after tool call across 1.0s (21s -> 22s).
	emit(8, protocol.EventMessageDelta, "turn-1", base.Add(21*time.Second), protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     chunk,
	})
	emit(9, protocol.EventMessageDelta, "turn-1", base.Add(22*time.Second), protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     chunk,
	})

	// Complete turn with exact usage: 10000 input + 200 output + 2000 cached, total wall time 22500ms,
	// while active streaming time excluding the 18s tool call is exactly 2000ms (1.0s + 1.0s).
	emit(10, protocol.EventTurnCompleted, "turn-1", base.Add(22500*time.Millisecond), protocol.TurnCompletedPayload{
		TurnID:     "turn-1",
		StopReason: "end_turn",
		DurationMs: 22500,
		Harness:    protocol.HarnessOMP,
		Usage: &protocol.TokenUsage{
			InputTokens:  10000,
			OutputTokens: 200,
			CachedTokens: 2000,
		},
	})

	snapDone := ps.snapshot(nil)
	itemsDone := BuildInterleavedTimeline(snapDone.Timelines["sess-1"], protocol.HarnessOMP, nil, false)
	var asstDone *TimelineRenderItem
	for i := range itemsDone {
		if itemsDone[i].Kind == TimelineKindAssistantTurn {
			asstDone = &itemsDone[i]
		}
	}
	if asstDone == nil || asstDone.TurnMetrics == nil {
		t.Fatalf("expected completed TurnMetrics")
	}
	m := asstDone.TurnMetrics
	if m.IsLive || m.IsEstimated {
		t.Fatalf("expected exact completed TurnMetrics, got %+v", m)
	}
	if m.TotalTokens != 12200 {
		t.Fatalf("expected exact TotalTokens=12200 (10000+200+2000), got %d", m.TotalTokens)
	}
	if m.ActiveStreamMs != 2000 {
		t.Fatalf("expected ActiveStreamMs=2000 (excluding tool call pause), got %d", m.ActiveStreamMs)
	}
	// 200 output tokens / 2.0s active stream = 100.0 tok/s (not diluted by 18s tool pause!).
	if math.Abs(m.TokensPerSec-100.0) > 0.2 {
		t.Fatalf("expected completed TokensPerSec=100.0, got %.2f", m.TokensPerSec)
	}
	if m.DurationMs != 22500 {
		t.Fatalf("expected wall DurationMs=22500, got %d", m.DurationMs)
	}
}

func TestComputeTurnMetricsCodexNoDoubleCountAndBatchFallback(t *testing.T) {
	// Codex OutputTokens already includes ReasoningTokens and InputTokens already includes CachedTokens.
	codexSummary := &TurnSummary{
		TurnID:     "turn-codex",
		DurationMs: 4000,
		Completed:  true,
		Usage: &protocol.TokenUsage{
			InputTokens:     12000,
			CachedTokens:    3000,
			OutputTokens:    400,
			ReasoningTokens: 120,
		},
	}
	m := ComputeTurnMetrics(protocol.HarnessCodex, codexSummary, nil, nil, false)
	if m == nil {
		t.Fatalf("expected non-nil TurnMetrics")
	}
	if m.TotalTokens != 12400 {
		t.Fatalf("Codex TotalTokens = %d, want 12400 (no double counting)", m.TotalTokens)
	}
	if m.OutputTokens != 400 || m.ReasoningTokens != 0 {
		t.Fatalf("Codex output/reasoning = (%d, %d), want (400, 0)", m.OutputTokens, m.ReasoningTokens)
	}
	// 400 output tokens / 4.0s duration = 100.0 tok/s
	if math.Abs(m.TokensPerSec-100.0) > 0.1 {
		t.Fatalf("Codex TokensPerSec = %.2f, want 100.0", m.TokensPerSec)
	}

	// Single-burst anomaly guard: 250ms active stream with 1000 output tokens would be 4000 tok/s,
	// so with a 10s wall DurationMs it falls back to DurationMs => 100 tok/s.
	burstSummary := &TurnSummary{
		TurnID:         "turn-burst",
		DurationMs:     10000,
		ActiveStreamMs: 250,
		Completed:      true,
		Usage: &protocol.TokenUsage{
			InputTokens:  5000,
			OutputTokens: 1000,
		},
	}
	mb := ComputeTurnMetrics(protocol.HarnessOMP, burstSummary, nil, nil, false)
	if mb == nil || math.Abs(mb.TokensPerSec-100.0) > 0.1 {
		t.Fatalf("expected batch fallback to 100.0 tok/s, got %+v", mb)
	}
}

func TestTurnMetricsFormattingParity(t *testing.T) {
	if got := FormatThroughputTPS(0, false); got != "" {
		t.Fatalf("FormatThroughputTPS(0) = %q, want empty", got)
	}
	if got := FormatThroughputTPS(58.44, true); got != "~58.4 tok/s" {
		t.Fatalf("FormatThroughputTPS(58.44, true) = %q", got)
	}
	if got := FormatThroughputTPS(142.3, false); got != "142 tok/s" {
		t.Fatalf("FormatThroughputTPS(142.3, false) = %q", got)
	}
	if got := FormatTurnTokenTotal(12500, "zh-CN", false); got != "1.25万 tok" {
		t.Fatalf("FormatTurnTokenTotal zh-CN = %q, want 1.25万 tok", got)
	}
	if got := FormatTurnTokenTotal(12500, "en-US", false); got != "12.5K tok" {
		t.Fatalf("FormatTurnTokenTotal en-US = %q, want 12.5K tok", got)
	}
	if got := FormatTurnTokenTotal(150_000_000, "zh-CN", false); got != "1.5亿 tok" {
		t.Fatalf("FormatTurnTokenTotal zh-CN yi = %q, want 1.5亿 tok", got)
	}
	if got := FormatTurnTokenTotal(840, "zh-CN", true); got != "~840 tok" {
		t.Fatalf("FormatTurnTokenTotal live = %q, want ~840 tok", got)
	}
	if got := FormatTurnDurationMs(420); got != "420ms" {
		t.Fatalf("FormatTurnDurationMs(420) = %q", got)
	}
	if got := FormatTurnDurationMs(3420); got != "3.4s" {
		t.Fatalf("FormatTurnDurationMs(3420) = %q", got)
	}
	if got := FormatTurnDurationMs(72_000); got != "1m 12s" {
		t.Fatalf("FormatTurnDurationMs(72000) = %q", got)
	}
	if got := FormatTurnDurationMs(3_600_000); got != "1h" {
		t.Fatalf("FormatTurnDurationMs(3600000) = %q", got)
	}
	if got := FormatTurnDurationMs(3_720_000); got != "1h 2m" {
		t.Fatalf("FormatTurnDurationMs(3720000) = %q", got)
	}
	if got := FormatTurnDurationMs(3_725_000); got != "1h 2m 5s" {
		t.Fatalf("FormatTurnDurationMs(3725000) = %q", got)
	}
	if got := FormatTurnMetricsCompactLine(&TurnMetrics{
		TokensPerSec: 74.2,
		TotalTokens:  12500,
		DurationMs:   72_000,
	}, "zh-CN"); got != "74.2 tok/s · 1m 12s" {
		t.Fatalf("FormatTurnMetricsCompactLine speed+duration = %q, want %q", got, "74.2 tok/s · 1m 12s")
	}
	if got := FormatTurnMetricsCompactLine(&TurnMetrics{
		DurationMs: 4820,
	}, "en-US"); got != "4.8s" {
		t.Fatalf("FormatTurnMetricsCompactLine duration-only = %q, want %q", got, "4.8s")
	}
	if got := FormatTurnMetricsCompactLine(&TurnMetrics{
		TotalTokens: 840,
		IsEstimated: true,
	}, "zh-CN"); got != "~840 tok" {
		t.Fatalf("FormatTurnMetricsCompactLine sparse token fallback = %q, want %q", got, "~840 tok")
	}
	if got := ThroughputBarCount(0, 5); got != 0 {
		t.Fatalf("ThroughputBarCount(0) = %d", got)
	}
	if got := ThroughputBarCount(12, 5); got < 1 || got > 2 {
		t.Fatalf("ThroughputBarCount(12, 5) = %d, expected 1..2", got)
	}
	if got := ThroughputBarCount(150, 5); got != 5 {
		t.Fatalf("ThroughputBarCount(150, 5) = %d, want 5", got)
	}
	if got := ThroughputSpeedTier(18); got != ThroughputTierSlow {
		t.Fatalf("tier(18) = %q", got)
	}
	if got := ThroughputSpeedTier(48); got != ThroughputTierSteady {
		t.Fatalf("tier(48) = %q", got)
	}
	if got := ThroughputSpeedTier(92); got != ThroughputTierFast {
		t.Fatalf("tier(92) = %q", got)
	}
}

func TestLiveThroughputSamplingCadenceDampsSubFrameBurstJitter(t *testing.T) {
	ps := newProjectionStore()
	base := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	emit := func(seq uint64, typ protocol.EventType, turnID string, ts time.Time, payload any) {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", typ, err)
		}
		ps.applyEvent("host-1", protocol.EventEnvelope{
			Seq:       seq,
			SessionID: "sess-cadence",
			TurnID:    turnID,
			Type:      typ,
			Timestamp: ts,
			Payload:   raw,
		})
	}

	emit(1, protocol.EventSessionCreated, "", base, protocol.Session{
		ID:      "sess-cadence",
		HostID:  "host-1",
		Harness: protocol.HarnessOMP,
		Status:  protocol.SessionRunning,
	})
	emit(2, protocol.EventTurnStarted, "t-cad", base, protocol.TurnStartedPayload{
		TurnID:  "t-cad",
		Prompt:  "Stream burst",
		Harness: protocol.HarnessOMP,
	})

	// t=100ms (10 tok), t=360ms (span 260ms >= 250ms -> immediate first live rate sample).
	chunk10 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" // 40 ASCII letters = 1000 units = 10 tok
	emit(3, protocol.EventMessageDelta, "t-cad", base.Add(100*time.Millisecond), protocol.MessageDeltaPayload{
		MessageID: "m1", Role: protocol.RoleAssistant, Delta: chunk10,
	})
	emit(4, protocol.EventMessageDelta, "t-cad", base.Add(360*time.Millisecond), protocol.MessageDeltaPayload{
		MessageID: "m1", Role: protocol.RoleAssistant, Delta: chunk10,
	})
	firstTPS := ps.timelines["sess-cadence"].Turns["t-cad"].LiveTokensPerSec
	if firstTPS <= 0 {
		t.Fatalf("expected initial live tok/s immediately once span >= 250ms, got %.2f", firstTPS)
	}

	// Sub-180ms burst delta at t=410ms (+50ms) with a 4x larger chunk must keep LiveTokensPerSec
	// steady rather than flickering on sub-frame intervals, while still advancing token totals.
	emit(5, protocol.EventMessageDelta, "t-cad", base.Add(410*time.Millisecond), protocol.MessageDeltaPayload{
		MessageID: "m1", Role: protocol.RoleAssistant, Delta: chunk10 + chunk10 + chunk10 + chunk10,
	})
	heldSummary := ps.timelines["sess-cadence"].Turns["t-cad"]
	if heldSummary.LiveTokensPerSec != firstTPS {
		t.Fatalf("expected sub-180ms delta to hold sampled rate %.1f, got %.1f", firstTPS, heldSummary.LiveTokensPerSec)
	}
	if heldSummary.EstimatedOutputTokens != 60 {
		t.Fatalf("expected token total to advance immediately to 60, got %d", heldSummary.EstimatedOutputTokens)
	}

	// Once >= 180ms passes (t=550ms, +190ms since t=360ms), LiveTokensPerSec updates smoothly.
	emit(6, protocol.EventMessageDelta, "t-cad", base.Add(550*time.Millisecond), protocol.MessageDeltaPayload{
		MessageID: "m1", Role: protocol.RoleAssistant, Delta: chunk10,
	})
	updatedTPS := ps.timelines["sess-cadence"].Turns["t-cad"].LiveTokensPerSec
	if updatedTPS <= firstTPS {
		t.Fatalf("expected LiveTokensPerSec to refresh after 180ms cadence (%.1f -> %.1f)", firstTPS, updatedTPS)
	}
}

func TestProjectionCompletedWallDurationFallbackAndDurationOnlyMetrics(t *testing.T) {
	ps := newProjectionStore()
	base := time.Date(2026, 12, 18, 4, 0, 0, 0, time.UTC)

	emit := func(seq uint64, typ protocol.EventType, turnID string, ts time.Time, payload any) {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", typ, err)
		}
		ps.applyEvent("host-1", protocol.EventEnvelope{
			Seq:       seq,
			SessionID: "sess-wall",
			TurnID:    turnID,
			Type:      typ,
			Timestamp: ts,
			Payload:   raw,
		})
	}

	emit(1, protocol.EventSessionCreated, "", base, protocol.Session{
		ID:      "sess-wall",
		HostID:  "host-1",
		Harness: protocol.HarnessCodex,
		Status:  protocol.SessionRunning,
	})
	emit(2, protocol.EventTurnStarted, "turn-short-payload", base, protocol.TurnStartedPayload{
		TurnID:  "turn-short-payload",
		Prompt:  "Fix build",
		Harness: protocol.HarnessCodex,
	})
	// Adapter reports a shorter internal sub-call DurationMs (3s), while real wall time from
	// EventTurnStarted -> EventTurnCompleted is 45s. Projection must use full 45s wall time.
	emit(3, protocol.EventTurnCompleted, "turn-short-payload", base.Add(45*time.Second), protocol.TurnCompletedPayload{
		TurnID:     "turn-short-payload",
		StopReason: "end_turn",
		DurationMs: 3000,
		Harness:    protocol.HarnessCodex,
		Usage:      &protocol.TokenUsage{InputTokens: 1000, OutputTokens: 200},
	})

	// Second turn: zero tokens/usage and DurationMs=0 in payload (e.g. cancelled/tool-only);
	// projection recovers full 12s wall time from EventTurnStarted -> EventTurnCompleted and
	// ComputeTurnMetrics still surfaces DurationMs for display.
	emit(4, protocol.EventTurnStarted, "turn-zero-tok", base.Add(60*time.Second), protocol.TurnStartedPayload{
		TurnID:  "turn-zero-tok",
		Prompt:  "Cancel me",
		Harness: protocol.HarnessCodex,
	})
	emit(5, protocol.EventTurnCompleted, "turn-zero-tok", base.Add(72*time.Second), protocol.TurnCompletedPayload{
		TurnID:     "turn-zero-tok",
		StopReason: "cancelled",
		DurationMs: 0,
		Harness:    protocol.HarnessCodex,
	})

	snap := ps.snapshot(nil)
	tl := snap.Timelines["sess-wall"]
	if got := tl.Turns["turn-short-payload"].DurationMs; got != 45_000 {
		t.Fatalf("turn-short-payload DurationMs = %d, want 45000", got)
	}
	s2 := tl.Turns["turn-zero-tok"]
	if s2.DurationMs != 12_000 {
		t.Fatalf("turn-zero-tok DurationMs = %d, want 12000", s2.DurationMs)
	}
	m2 := ComputeTurnMetrics(protocol.HarnessCodex, &s2, nil, nil, false)
	if m2 == nil || !m2.HasDisplayData() || m2.DurationMs != 12_000 {
		t.Fatalf("expected duration-only TurnMetrics with 12000ms, got %+v", m2)
	}
	if got := FormatTurnMetricsCompactLine(m2, "zh-CN"); got != "12s" {
		t.Fatalf("FormatTurnMetricsCompactLine(m2) = %q, want %q", got, "12s")
	}
}
