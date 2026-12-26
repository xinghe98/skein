package client

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// turnStreamPauseThreshold caps consecutive delta gaps counted toward active
	// generation time so tool executions or approval pauses do not dilute tok/s.
	turnStreamPauseThreshold = 2500 * time.Millisecond

	// turnLiveWindowDuration is the sliding window used for responsive live tok/s
	// updates while an agent is streaming tokens (OMP-throughput style).
	turnLiveWindowDuration = 2500 * time.Millisecond

	// turnLiveMinWindowSpan avoids wildly inflated spikes on the very first 1-2 chunks.
	turnLiveMinWindowSpan = 250 * time.Millisecond

	// turnLiveSampleCadence bounds how frequently LiveTokensPerSec updates during
	// high-frequency token bursts (~5.5Hz) so the bottom throughput readout remains
	// legible and avoids sub-frame width/digit oscillation across 99.9 <-> 100 boundaries.
	turnLiveSampleCadence = 180 * time.Millisecond

	// turnActiveStreamMinMs requires at least 200ms of tracked active generation
	// before preferring active_stream_ms over TurnCompletedPayload.DurationMs.
	turnActiveStreamMinMs = int64(200)

	// turnMaxPlausibleBatchTPS guards against single-burst / hidden-thinking flushes
	// where active_stream_ms captures only a tiny tail burst of a much longer turn.
	turnMaxPlausibleBatchTPS = 1500.0
)

// ThroughputTier classifies a turn's token generation speed into semantic UI tiers
// mapped to theme tokens on Desktop and Mobile.
type ThroughputTier string

const (
	ThroughputTierNone   ThroughputTier = ""
	ThroughputTierSlow   ThroughputTier = "slow"
	ThroughputTierSteady ThroughputTier = "steady"
	ThroughputTierFast   ThroughputTier = "fast"
)

// TurnMetrics is the canonical per-turn token throughput and total token telemetry
// projected onto assistant timeline items across Desktop and Mobile.
type TurnMetrics struct {
	TokensPerSec     float64 `json:"tokens_per_sec,omitempty"`
	TotalTokens      int64   `json:"total_tokens,omitempty"`
	InputTokens      int64   `json:"input_tokens,omitempty"`
	OutputTokens     int64   `json:"output_tokens,omitempty"`
	ReasoningTokens  int64   `json:"reasoning_tokens,omitempty"`
	CachedTokens     int64   `json:"cached_tokens,omitempty"`
	CacheWriteTokens int64   `json:"cache_write_tokens,omitempty"`
	DurationMs       int64   `json:"duration_ms,omitempty"`
	ActiveStreamMs   int64   `json:"active_stream_ms,omitempty"`
	TTFTMs           int64   `json:"ttft_ms,omitempty"`
	IsLive           bool    `json:"is_live,omitempty"`
	IsEstimated      bool    `json:"is_estimated,omitempty"`
}

// HasDisplayData reports whether this TurnMetrics contains meaningful speed,
// duration, or token-count telemetry worth rendering on an assistant reply.
func (m *TurnMetrics) HasDisplayData() bool {
	if m == nil {
		return false
	}
	return m.TotalTokens > 0 || m.TokensPerSec > 0 || m.DurationMs > 0
}

// Clone returns a shallow copy of TurnMetrics (safe because all fields are values).
func (m *TurnMetrics) Clone() *TurnMetrics {
	if m == nil {
		return nil
	}
	cp := *m
	return &cp
}

// turnStreamSample records one streamed delta's timestamp and weighted token units
// for live sliding-window throughput estimation.
type turnStreamSample struct {
	ts    time.Time
	units int64
}

// EstimateTokenUnits computes additive weighted token units (100 units = 1 token)
// using a CJK-aware lightweight heuristic. Strict additivity guarantees that
// streaming a response as 1-char deltas yields the same count as a single chunk.
func EstimateTokenUnits(text string) int64 {
	if text == "" {
		return 0
	}
	var units int64
	for _, r := range text {
		switch {
		case isCJKOrFullwidthRune(r):
			units += 67
		case r <= 0x7F && !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')):
			units += 30
		default:
			units += 25
		}
	}
	return units
}

func isCJKOrFullwidthRune(r rune) bool {
	return (r >= 0x2E80 && r <= 0x9FFF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFF00 && r <= 0xFFEF) ||
		(r >= 0x20000 && r <= 0x2FA1F)
}

// TokenUnitsToCount converts weighted token units (100 units = 1 token) into a
// rounded non-negative token count (minimum 1 whenever units > 0).
func TokenUnitsToCount(units int64) int64 {
	if units <= 0 {
		return 0
	}
	n := (units + 50) / 100
	if n < 1 {
		return 1
	}
	return n
}

// EstimateTextTokens returns a CJK-aware approximate token count for text.
func EstimateTextTokens(text string) int64 {
	return TokenUnitsToCount(EstimateTokenUnits(text))
}

// ComputeTurnMetrics derives canonical per-reply throughput and token totals from
// a projected TurnSummary (plus optional message/thought fallback text).
func ComputeTurnMetrics(
	harness protocol.HarnessKind,
	summary *TurnSummary,
	message *TimelineMessage,
	thoughts []ThoughtBlock,
	isStreaming bool,
) *TurnMetrics {
	if summary != nil && summary.Completed && summary.Usage != nil {
		uncachedIn, cacheRead, cacheWrite, outTok, reasonTok := protocol.EffectiveTokenComponents(harness, *summary.Usage)
		totalTok := protocol.EffectiveTotalTokens(harness, *summary.Usage)
		if totalTok > 0 {
			genTok := outTok + reasonTok
			genMs := resolveCompletedGenerationMs(summary, genTok)
			var tps float64
			if genTok > 0 && genMs > 0 {
				tps = roundTPS(float64(genTok) / (float64(genMs) / 1000.0))
			}
			durMs := resolveCompletedWallDurationMs(summary, genMs)
			return &TurnMetrics{
				TokensPerSec:     tps,
				TotalTokens:      totalTok,
				InputTokens:      uncachedIn,
				OutputTokens:     outTok,
				ReasoningTokens:  reasonTok,
				CachedTokens:     cacheRead,
				CacheWriteTokens: cacheWrite,
				DurationMs:       durMs,
				ActiveStreamMs:   summary.ActiveStreamMs,
				TTFTMs:           computeTurnTTFTMs(summary),
				IsLive:           false,
				IsEstimated:      false,
			}
		}
	}

	// Live streaming or completed turn without harness Usage: estimate generated
	// tokens from tracked streamed units or fallback assistant/thought text.
	var estOut int64
	if summary != nil {
		if summary.EstimatedOutputTokens > 0 {
			estOut = summary.EstimatedOutputTokens
		} else if summary.StreamedTokenUnits > 0 {
			estOut = TokenUnitsToCount(summary.StreamedTokenUnits)
		}
	}
	if estOut <= 0 {
		estOut = estimateTurnFallbackTokens(message, thoughts)
	}
	if estOut <= 0 {
		if summary != nil && summary.Completed {
			if durMs := resolveCompletedWallDurationMs(summary, 0); durMs > 0 {
				return &TurnMetrics{
					DurationMs:     durMs,
					ActiveStreamMs: summary.ActiveStreamMs,
					TTFTMs:         computeTurnTTFTMs(summary),
					IsLive:         false,
					IsEstimated:    false,
				}
			}
		}
		return nil
	}

	effectiveLive := isStreaming && (summary == nil || !summary.Completed)
	var tps float64
	var durMs int64
	var activeMs int64
	var ttftMs int64
	if summary != nil {
		activeMs = summary.ActiveStreamMs
		ttftMs = computeTurnTTFTMs(summary)
		if effectiveLive {
			if summary.LiveTokensPerSec > 0 {
				tps = roundTPS(summary.LiveTokensPerSec)
			} else if summary.ActiveStreamMs >= turnActiveStreamMinMs {
				tps = roundTPS(float64(estOut) / (float64(summary.ActiveStreamMs) / 1000.0))
			} else if spanMs := tokenSpanMs(summary); spanMs >= turnActiveStreamMinMs {
				tps = roundTPS(float64(estOut) / (float64(spanMs) / 1000.0))
			}
			durMs = resolveLiveWallDurationMs(summary)
		} else {
			genMs := resolveCompletedGenerationMs(summary, estOut)
			if genMs > 0 {
				tps = roundTPS(float64(estOut) / (float64(genMs) / 1000.0))
			}
			durMs = resolveCompletedWallDurationMs(summary, genMs)
		}
	}

	m := &TurnMetrics{
		TokensPerSec:   tps,
		TotalTokens:    estOut,
		OutputTokens:   estOut,
		DurationMs:     durMs,
		ActiveStreamMs: activeMs,
		TTFTMs:         ttftMs,
		IsLive:         effectiveLive,
		IsEstimated:    true,
	}
	if !m.HasDisplayData() {
		return nil
	}
	return m
}

func resolveCompletedGenerationMs(summary *TurnSummary, generatedTokens int64) int64 {
	if summary == nil {
		return 0
	}
	if summary.ActiveStreamMs >= turnActiveStreamMinMs {
		if generatedTokens > 0 && summary.DurationMs > summary.ActiveStreamMs {
			candidateTPS := float64(generatedTokens) / (float64(summary.ActiveStreamMs) / 1000.0)
			if candidateTPS > turnMaxPlausibleBatchTPS {
				return summary.DurationMs
			}
		}
		return summary.ActiveStreamMs
	}
	if summary.DurationMs > 0 {
		return summary.DurationMs
	}
	if spanMs := tokenSpanMs(summary); spanMs >= 100 {
		return spanMs
	}
	if summary.ActiveStreamMs > 0 {
		return summary.ActiveStreamMs
	}
	return 0
}

func latestTurnTimestamp(summary *TurnSummary) time.Time {
	if summary == nil {
		return time.Time{}
	}
	latest := summary.CompletedAt
	for _, ts := range []time.Time{summary.LastActivityAt, summary.LastTokenAt, summary.FirstTokenAt} {
		if !ts.IsZero() && (latest.IsZero() || ts.After(latest)) {
			latest = ts
		}
	}
	return latest
}

// resolveCompletedWallDurationMs returns the total wall-clock duration (ms) from
// when the user sent the message (StartedAt / daemon TurnStarted) until the turn
// completed or ended, falling back to fallbackGenMs only when timestamps and
// DurationMs are absent.
func resolveCompletedWallDurationMs(summary *TurnSummary, fallbackGenMs int64) int64 {
	if summary == nil {
		return fallbackGenMs
	}
	durMs := summary.DurationMs
	if !summary.StartedAt.IsZero() && !summary.CompletedAt.IsZero() && summary.CompletedAt.After(summary.StartedAt) {
		if wall := summary.CompletedAt.Sub(summary.StartedAt).Milliseconds(); wall > durMs {
			durMs = wall
		}
	}
	if durMs <= 0 && !summary.StartedAt.IsZero() {
		if latest := latestTurnTimestamp(summary); !latest.IsZero() && latest.After(summary.StartedAt) {
			durMs = latest.Sub(summary.StartedAt).Milliseconds()
		}
	}
	if durMs <= 0 {
		return fallbackGenMs
	}
	return durMs
}

// resolveLiveWallDurationMs returns the elapsed wall-clock duration (ms) since
// the user sent the message while a turn is still running, preferring wall time
// from StartedAt over active streaming time so tool/thinking pauses are included.
func resolveLiveWallDurationMs(summary *TurnSummary) int64 {
	if summary == nil {
		return 0
	}
	if !summary.StartedAt.IsZero() {
		if latest := latestTurnTimestamp(summary); !latest.IsZero() && latest.After(summary.StartedAt) {
			return latest.Sub(summary.StartedAt).Milliseconds()
		}
	}
	if summary.ActiveStreamMs > 0 {
		return summary.ActiveStreamMs
	}
	return tokenSpanMs(summary)
}

func tokenSpanMs(summary *TurnSummary) int64 {
	if summary == nil || summary.FirstTokenAt.IsZero() || summary.LastTokenAt.IsZero() {
		return 0
	}
	if !summary.LastTokenAt.After(summary.FirstTokenAt) {
		return 0
	}
	return summary.LastTokenAt.Sub(summary.FirstTokenAt).Milliseconds()
}

func computeTurnTTFTMs(summary *TurnSummary) int64 {
	if summary == nil || summary.StartedAt.IsZero() || summary.FirstTokenAt.IsZero() {
		return 0
	}
	if !summary.FirstTokenAt.After(summary.StartedAt) {
		return 0
	}
	return summary.FirstTokenAt.Sub(summary.StartedAt).Milliseconds()
}

func estimateTurnFallbackTokens(message *TimelineMessage, thoughts []ThoughtBlock) int64 {
	var units int64
	if message != nil && message.Content != "" {
		units += EstimateTokenUnits(message.Content)
	}
	for _, tb := range thoughts {
		if tb.Content != "" {
			units += EstimateTokenUnits(tb.Content)
		}
	}
	return TokenUnitsToCount(units)
}

func roundTPS(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return math.Round(v*10) / 10
}

// FormatThroughputTPS formats a token throughput rate as an OMP-style readout
// (e.g. "74.2 tok/s", "142 tok/s", or "~58.4 tok/s" when estimated).
func FormatThroughputTPS(tps float64, estimated bool) string {
	if math.IsNaN(tps) || math.IsInf(tps, 0) || tps <= 0 {
		return ""
	}
	prefix := ""
	if estimated {
		prefix = "~"
	}
	if tps >= 99.95 {
		return fmt.Sprintf("%s%.0f tok/s", prefix, tps)
	}
	if tps < 0.1 {
		tps = 0.1
	}
	return fmt.Sprintf("%s%.1f tok/s", prefix, tps)
}

// FormatTurnTokenTotal formats a turn's total token count using locale-appropriate
// compact units (万/亿 for zh*, K/M/B for en*), with an optional "~" prefix when estimated.
func FormatTurnTokenTotal(totalTokens int64, locale string, estimated bool) string {
	if totalTokens <= 0 {
		return ""
	}
	prefix := ""
	if estimated {
		prefix = "~"
	}
	return fmt.Sprintf("%s%s tok", prefix, FormatCompactTokensForLocale(totalTokens, locale))
}

// FormatTurnDurationMs formats a millisecond turn or TTFT duration concisely
// (e.g. "420ms", "3.4s", "18s", "1m 12s", "1h 2m 5s").
func FormatTurnDurationMs(ms int64) string {
	if ms <= 0 {
		return ""
	}
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	if ms < 10_000 {
		return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
	}
	totalSec := int64(math.Round(float64(ms) / 1000.0))
	if totalSec < 60 {
		return fmt.Sprintf("%ds", totalSec)
	}
	if totalSec < 3600 {
		return fmt.Sprintf("%dm %ds", totalSec/60, totalSec%60)
	}
	hours := totalSec / 3600
	mins := (totalSec % 3600) / 60
	secs := totalSec % 60
	if secs > 0 {
		return fmt.Sprintf("%dh %dm %ds", hours, mins, secs)
	}
	if mins > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dh", hours)
}

// ThroughputGaugeRatio maps a tok/s rate onto a smooth 0..1 logarithmic fill
// ratio for the OMP-style visual throughput meter (0 -> 0.0, 20 -> ~0.36, 70 -> ~0.74, 140+ -> 1.0).
func ThroughputGaugeRatio(tps float64) float32 {
	if math.IsNaN(tps) || math.IsInf(tps, 0) || tps <= 0 {
		return 0
	}
	r := math.Log1p(tps/15.0) / math.Log1p(140.0/15.0)
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return float32(r)
}

// ThroughputBarCount returns the number of lit bars in [0, totalBars] for a given
// throughput rate, always lighting at least 1 bar whenever tps > 0.
func ThroughputBarCount(tps float64, totalBars int) int {
	if totalBars <= 0 || math.IsNaN(tps) || math.IsInf(tps, 0) || tps <= 0 {
		return 0
	}
	filled := int(math.Ceil(float64(ThroughputGaugeRatio(tps)) * float64(totalBars)))
	if filled < 1 {
		return 1
	}
	if filled > totalBars {
		return totalBars
	}
	return filled
}

// ThroughputSpeedTier classifies throughput into semantic speed bands so Desktop
// and Mobile apply matching theme tokens.
func ThroughputSpeedTier(tps float64) ThroughputTier {
	if math.IsNaN(tps) || math.IsInf(tps, 0) || tps <= 0 {
		return ThroughputTierNone
	}
	switch {
	case tps >= 70.0:
		return ThroughputTierFast
	case tps >= 25.0:
		return ThroughputTierSteady
	default:
		return ThroughputTierSlow
	}
}

// FormatTurnMetricsCompactLine returns the single-line OMP-style summary string
// combining throughput and end-to-end total duration (e.g. "74.2 tok/s · 1m 12s"),
// falling back to compact token total only when neither throughput nor duration is present.
func FormatTurnMetricsCompactLine(m *TurnMetrics, locale string) string {
	if !m.HasDisplayData() {
		return ""
	}
	var parts []string
	if speed := FormatThroughputTPS(m.TokensPerSec, m.IsEstimated); speed != "" {
		parts = append(parts, speed)
	}
	if dur := FormatTurnDurationMs(m.DurationMs); dur != "" {
		parts = append(parts, dur)
	}
	if len(parts) == 0 {
		if total := FormatTurnTokenTotal(m.TotalTokens, locale, m.IsEstimated); total != "" {
			parts = append(parts, total)
		}
	}
	return strings.Join(parts, " · ")
}

func turnTrackKey(sessionID, turnID string) string {
	return sessionID + "\x00" + turnID
}

func (ps *projectionStore) cleanupSessionTurnTrackers(sessionID string) {
	if ps == nil || sessionID == "" || len(ps.turnStreamTrack) == 0 {
		return
	}
	prefix := sessionID + "\x00"
	for k := range ps.turnStreamTrack {
		if strings.HasPrefix(k, prefix) {
			delete(ps.turnStreamTrack, k)
		}
	}
}

func (ps *projectionStore) ensureTurnTracker(sessionID, turnID string) *turnStreamTracker {
	if ps.turnStreamTrack == nil {
		ps.turnStreamTrack = make(map[string]*turnStreamTracker)
	}
	key := turnTrackKey(sessionID, turnID)
	tr, ok := ps.turnStreamTrack[key]
	if !ok {
		tr = &turnStreamTracker{}
		ps.turnStreamTrack[key] = tr
	}
	return tr
}

func (ps *projectionStore) recordTurnStarted(tl *SessionTimeline, sessionID, turnID string, ts time.Time) {
	turnID = strings.TrimSpace(turnID)
	if tl == nil || turnID == "" {
		return
	}
	if tl.Turns == nil {
		tl.Turns = make(map[string]TurnSummary)
	}
	summary := tl.Turns[turnID]
	summary.TurnID = turnID
	if !ts.IsZero() && (summary.StartedAt.IsZero() || ts.Before(summary.StartedAt)) {
		summary.StartedAt = ts
	}
	tl.Turns[turnID] = summary
	if sessionID != "" {
		ps.ensureTurnTracker(sessionID, turnID)
	}
}

func (ps *projectionStore) recordTurnToolActivity(tl *SessionTimeline, sessionID, turnID string, ts time.Time) {
	turnID = strings.TrimSpace(turnID)
	if ps == nil || sessionID == "" || turnID == "" || ts.IsZero() {
		return
	}
	tr := ps.ensureTurnTracker(sessionID, turnID)
	if tr.lastToolAt.IsZero() || ts.After(tr.lastToolAt) {
		tr.lastToolAt = ts
	}
	if tl != nil {
		if tl.Turns == nil {
			tl.Turns = make(map[string]TurnSummary)
		}
		summary := tl.Turns[turnID]
		summary.TurnID = turnID
		if summary.LastActivityAt.IsZero() || ts.After(summary.LastActivityAt) {
			summary.LastActivityAt = ts
		}
		tl.Turns[turnID] = summary
	}
}

func (ps *projectionStore) recordTurnDelta(tl *SessionTimeline, sessionID, turnID, delta string, ts time.Time) {
	turnID = strings.TrimSpace(turnID)
	if tl == nil || turnID == "" || delta == "" {
		return
	}
	units := EstimateTokenUnits(delta)
	if units <= 0 {
		return
	}
	if tl.Turns == nil {
		tl.Turns = make(map[string]TurnSummary)
	}
	summary := tl.Turns[turnID]
	summary.TurnID = turnID
	if !ts.IsZero() && (summary.FirstTokenAt.IsZero() || ts.Before(summary.FirstTokenAt)) {
		summary.FirstTokenAt = ts
	}

	var tr *turnStreamTracker
	if ps != nil && sessionID != "" {
		tr = ps.ensureTurnTracker(sessionID, turnID)
	}
	if !summary.LastTokenAt.IsZero() && !ts.IsZero() && ts.After(summary.LastTokenAt) {
		gap := ts.Sub(summary.LastTokenAt)
		toolIntervened := tr != nil && !tr.lastToolAt.IsZero() && tr.lastToolAt.After(summary.LastTokenAt)
		if !toolIntervened && gap <= turnStreamPauseThreshold {
			summary.ActiveStreamMs += gap.Milliseconds()
		} else if tr != nil {
			// Reset the rolling window across a tool execution / long stall pause so
			// live tok/s reflects the resumed generation burst cleanly.
			tr.samples = tr.samples[:0]
			tr.lastRateSampleAt = time.Time{}
		}
	}
	if !ts.IsZero() && (summary.LastTokenAt.IsZero() || ts.After(summary.LastTokenAt)) {
		summary.LastTokenAt = ts
	}
	if !ts.IsZero() && (summary.LastActivityAt.IsZero() || ts.After(summary.LastActivityAt)) {
		summary.LastActivityAt = ts
	}
	summary.StreamedTokenUnits += units
	summary.EstimatedOutputTokens = TokenUnitsToCount(summary.StreamedTokenUnits)

	if tr != nil && !ts.IsZero() {
		sample := turnStreamSample{ts: ts, units: units}
		if n := len(tr.samples); n == 0 || !ts.Before(tr.samples[n-1].ts) {
			tr.samples = append(tr.samples, sample)
		} else {
			// Insert earlier backfill/out-of-order delta in sorted timestamp order.
			lo, hi := 0, n
			for lo < hi {
				mid := lo + (hi-lo)/2
				if tr.samples[mid].ts.After(ts) {
					hi = mid
				} else {
					lo = mid + 1
				}
			}
			tr.samples = append(tr.samples, turnStreamSample{})
			copy(tr.samples[lo+1:], tr.samples[lo:])
			tr.samples[lo] = sample
		}
		latestTS := tr.samples[len(tr.samples)-1].ts
		cutoff := latestTS.Add(-turnLiveWindowDuration)
		trimIdx := 0
		for trimIdx < len(tr.samples)-1 && tr.samples[trimIdx].ts.Before(cutoff) {
			trimIdx++
		}
		if trimIdx > 0 {
			tr.samples = append(tr.samples[:0], tr.samples[trimIdx:]...)
		}
		if len(tr.samples) > 256 {
			tr.samples = append(tr.samples[:0], tr.samples[len(tr.samples)-256:]...)
		}

		if len(tr.samples) >= 2 {
			span := tr.samples[len(tr.samples)-1].ts.Sub(tr.samples[0].ts)
			if span >= turnLiveMinWindowSpan {
				var windowUnits int64
				for i := 1; i < len(tr.samples); i++ {
					windowUnits += tr.samples[i].units
				}
				if windowUnits > 0 {
					candidateTPS := roundTPS((float64(windowUnits) / 100.0) / span.Seconds())
					if candidateTPS > 0 && (summary.LiveTokensPerSec <= 0 ||
						tr.lastRateSampleAt.IsZero() ||
						!latestTS.Before(tr.lastRateSampleAt.Add(turnLiveSampleCadence))) {
						summary.LiveTokensPerSec = candidateTPS
						if latestTS.After(tr.lastRateSampleAt) {
							tr.lastRateSampleAt = latestTS
						}
					}
				}
			}
		}
	}
	if summary.LiveTokensPerSec <= 0 && summary.ActiveStreamMs >= turnActiveStreamMinMs {
		summary.LiveTokensPerSec = roundTPS((float64(summary.StreamedTokenUnits) / 100.0) / (float64(summary.ActiveStreamMs) / 1000.0))
	}

	tl.Turns[turnID] = summary
}
