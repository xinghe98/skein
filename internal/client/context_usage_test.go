package client

import (
	"math"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestComputeSessionContextUsageExactAndModelSwitch(t *testing.T) {
	harnesses := []protocol.HarnessInfo{
		{
			Kind: protocol.HarnessOMP,
			Models: []protocol.ModelInfo{
				{ID: "anthropic/claude-opus-4-6", ContextWindow: 200_000, Default: true},
				{ID: "google/gemini-4-neon", ContextWindow: 1_000_000},
			},
		},
	}

	tl := &SessionTimeline{
		SessionID: "sess-ctx-1",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "hello"},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "world"},
			{ID: "u2", Seq: 3, TurnID: "t2", Role: protocol.RoleUser, Content: "more"},
			{ID: "a2", Seq: 4, TurnID: "t2", Role: protocol.RoleAssistant, Content: "reply"},
		},
		Turns: map[string]TurnSummary{
			"t1": {
				TurnID:       "t1",
				Model:        "anthropic/claude-opus-4-6",
				Completed:    true,
				CompletedSeq: 2,
				Usage: &protocol.TokenUsage{
					InputTokens:   10_000,
					OutputTokens:  2_000,
					ContextTokens: 12_000,
					ContextWindow: 200_000,
				},
			},
			"t2": {
				TurnID:       "t2",
				Model:        "anthropic/claude-opus-4-6",
				Completed:    true,
				CompletedSeq: 5,
				Usage: &protocol.TokenUsage{
					// Multi-step turn billed 450K cumulative, but final step context is 150K.
					InputTokens:   400_000,
					OutputTokens:  50_000,
					ContextTokens: 150_000,
					ContextWindow: 200_000,
				},
			},
		},
	}

	// Same model: uses ContextTokens (150K, NOT 450K sum!) over 200K = 75% (warning).
	u := ComputeSessionContextUsage(protocol.HarnessOMP, "anthropic/claude-opus-4-6", harnesses, tl, false)
	if !u.Valid() {
		t.Fatalf("expected valid ContextWindowUsage")
	}
	if u.UsedTokens != 150_000 || u.MaxTokens != 200_000 {
		t.Fatalf("used/max = (%d, %d), want (150000, 200000)", u.UsedTokens, u.MaxTokens)
	}
	if math.Abs(u.Percent-75.0) > 0.1 || u.Level != ContextLevelWarning {
		t.Fatalf("percent/level = (%.1f, %q), want (75.0, warning)", u.Percent, u.Level)
	}
	if got := FormatContextUsageCompact(u, "zh-CN"); got != "75% · 15万/20万" {
		t.Fatalf("zh-CN compact = %q, want %q", got, "75% · 15万/20万")
	}
	if got := FormatContextUsageCompact(u, "en-US"); got != "75% · 150K/200K" {
		t.Fatalf("en-US compact = %q, want %q", got, "75% · 150K/200K")
	}

	// User switches model to 1M-context Gemini -> denominator immediately updates to 1,000,000 => 15% (normal).
	uSwitched := ComputeSessionContextUsage(protocol.HarnessOMP, "google/gemini-4-neon", harnesses, tl, false)
	if !uSwitched.Valid() || uSwitched.MaxTokens != 1_000_000 {
		t.Fatalf("switched max = %+v, want 1000000", uSwitched)
	}
	if math.Abs(uSwitched.Percent-15.0) > 0.1 || uSwitched.Level != ContextLevelNormal {
		t.Fatalf("switched percent/level = (%.1f, %q), want (15.0, normal)", uSwitched.Percent, uSwitched.Level)
	}
}

func TestComputeSessionContextUsageLiveIncrementAndCritical(t *testing.T) {
	tl := &SessionTimeline{
		SessionID: "sess-ctx-live",
		Messages: []TimelineMessage{
			{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "hi"},
			{ID: "a1", Seq: 2, TurnID: "t1", Role: protocol.RoleAssistant, Content: "ok"},
			{ID: "u2", Seq: 3, TurnID: "t2", Role: protocol.RoleUser, Content: "next"},
		},
		Turns: map[string]TurnSummary{
			"t1": {
				TurnID:       "t1",
				Model:        "gpt-5.3-codex",
				Completed:    true,
				CompletedSeq: 2,
				Usage: &protocol.TokenUsage{
					InputTokens:   360_000,
					OutputTokens:  8_000,
					ContextTokens: 368_000,
					ContextWindow: 400_000,
				},
			},
			"t2": {
				TurnID:                "t2",
				Completed:             false,
				StartedAt:             time.Now().UTC(),
				EstimatedOutputTokens: 4_000,
			},
		},
	}

	u := ComputeSessionContextUsage(protocol.HarnessCodex, "gpt-5.3-codex", nil, tl, true)
	if !u.Valid() {
		t.Fatalf("expected valid live ContextWindowUsage")
	}
	if u.UsedTokens != 372_000 || !u.IsLive || u.IsEstimated {
		t.Fatalf("live usage = %+v, want Used=372000 IsLive=true IsEstimated=false", u)
	}
	if u.Level != ContextLevelCritical {
		t.Fatalf("level = %q, want critical (93%%)", u.Level)
	}
	if u.RemainingTokens() != 28_000 {
		t.Fatalf("remaining = %d, want 28000", u.RemainingTokens())
	}
}

func TestComputeSessionContextUsageEmptyDraftUsesDefaultModelLimit(t *testing.T) {
	harnesses := []protocol.HarnessInfo{
		{
			Kind: protocol.HarnessCodex,
			Models: []protocol.ModelInfo{
				{ID: "gpt-5.3-codex", ContextWindow: 400_000, Default: true},
			},
		},
	}
	u := ComputeSessionContextUsage(protocol.HarnessCodex, "", harnesses, nil, false)
	if !u.Valid() {
		t.Fatalf("expected valid 0%% ContextWindowUsage for draft session with default model")
	}
	if u.UsedTokens != 0 || u.MaxTokens != 400_000 || u.Ratio != 0 || u.Level != ContextLevelNormal {
		t.Fatalf("unexpected draft usage = %+v", u)
	}
	if got := FormatContextUsageCompact(u, "zh-CN"); got != "0% · 0/40万" {
		t.Fatalf("draft zh-CN = %q, want 0%% · 0/40万", got)
	}
	if got := FormatContextUsagePercentReadout(u); got != "0%" {
		t.Fatalf("draft percent readout = %q, want 0%%", got)
	}
}

func TestFormatContextUsagePercentReadout(t *testing.T) {
	if got := FormatContextUsagePercentReadout(nil); got != "" {
		t.Fatalf("nil usage = %q, want empty", got)
	}
	if got := FormatContextUsagePercentReadout(&ContextWindowUsage{}); got != "" {
		t.Fatalf("invalid usage = %q, want empty", got)
	}
	exact := BuildContextWindowUsage(48_200, 200_000, "claude-opus-4-6", false, false)
	if got := FormatContextUsagePercentReadout(exact); got != "24%" {
		t.Fatalf("exact 24%% = %q, want 24%%", got)
	}
	small := BuildContextWindowUsage(8_400, 200_000, "claude-opus-4-6", false, false)
	if got := FormatContextUsagePercentReadout(small); got != "4.2%" {
		t.Fatalf("small 4.2%% = %q, want 4.2%%", got)
	}
	est := BuildContextWindowUsage(125_000, 200_000, "claude-opus-4-6", true, false)
	if got := FormatContextUsagePercentReadout(est); got != "~62%" {
		t.Fatalf("estimated 62%% = %q, want ~62%%", got)
	}
	zeroEst := BuildContextWindowUsage(0, 200_000, "claude-opus-4-6", true, false)
	if got := FormatContextUsagePercentReadout(zeroEst); got != "0%" {
		t.Fatalf("zero estimated = %q, want 0%%", got)
	}
}
