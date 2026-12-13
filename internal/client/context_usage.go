package client

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

// ContextUsageLevel classifies current context window pressure for semantic
// coloring on the OMP-style composer top-edge progress bar.
type ContextUsageLevel string

const (
	ContextLevelNormal   ContextUsageLevel = "normal"   // < 70%
	ContextLevelWarning  ContextUsageLevel = "warning"  // 70% .. < 90%
	ContextLevelCritical ContextUsageLevel = "critical" // >= 90%

	ContextWarningRatio  = 0.70
	ContextCriticalRatio = 0.90
)

// ContextWindowUsage is the canonical per-session context window occupancy
// projection consumed by both Desktop and Mobile composer top-edge progress bars.
type ContextWindowUsage struct {
	UsedTokens  int64             `json:"used_tokens"`
	MaxTokens   int64             `json:"max_tokens"`
	Ratio       float64           `json:"ratio"`
	Percent     float64           `json:"percent"`
	Level       ContextUsageLevel `json:"level"`
	ModelID     string            `json:"model_id,omitempty"`
	IsEstimated bool              `json:"is_estimated,omitempty"`
	IsLive      bool              `json:"is_live,omitempty"`
}

// Valid reports whether u carries a valid positive model context window denominator.
func (u *ContextWindowUsage) Valid() bool {
	return u != nil && u.MaxTokens > 0
}

// RemainingTokens returns max(0, MaxTokens - UsedTokens).
func (u *ContextWindowUsage) RemainingTokens() int64 {
	if !u.Valid() {
		return 0
	}
	rem := u.MaxTokens - u.UsedTokens
	if rem < 0 {
		return 0
	}
	return rem
}

// Clone returns a copy of u (safe for lock-free UI snapshots).
func (u *ContextWindowUsage) Clone() *ContextWindowUsage {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

// ContextUsageLevelForRatio maps a 0..1 context usage ratio into OMP-style
// semantic pressure levels (normal < 70%, warning < 90%, critical >= 90%).
func ContextUsageLevelForRatio(ratio float64) ContextUsageLevel {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < ContextWarningRatio {
		return ContextLevelNormal
	}
	if ratio < ContextCriticalRatio {
		return ContextLevelWarning
	}
	return ContextLevelCritical
}

// BuildContextWindowUsage constructs a normalized ContextWindowUsage from raw
// numerator/denominator counts. Returns nil when maxTokens <= 0.
func BuildContextWindowUsage(
	usedTokens, maxTokens int64,
	modelID string,
	isEstimated, isLive bool,
) *ContextWindowUsage {
	if maxTokens <= 0 {
		return nil
	}
	if usedTokens < 0 {
		usedTokens = 0
	}
	rawRatio := float64(usedTokens) / float64(maxTokens)
	clampedRatio := rawRatio
	if clampedRatio < 0 {
		clampedRatio = 0
	} else if clampedRatio > 1 {
		clampedRatio = 1
	}
	pct := math.Round(rawRatio*1000.0) / 10.0
	if pct < 0 || math.IsNaN(pct) || math.IsInf(pct, 0) {
		pct = 0
	}
	return &ContextWindowUsage{
		UsedTokens:  usedTokens,
		MaxTokens:   maxTokens,
		Ratio:       clampedRatio,
		Percent:     pct,
		Level:       ContextUsageLevelForRatio(rawRatio),
		ModelID:     strings.TrimSpace(modelID),
		IsEstimated: isEstimated,
		IsLive:      isLive,
	}
}

// ComputeSessionContextUsage derives a session's current context window usage
// relative to the active model's maximum context limit.
//
// Numerator:
//   - Latest completed turn's exact ContextTokens (the final LLM request's context
//     occupancy, not summed across intermediate tool steps), falling back to
//     EffectiveTotalTokens(harness, usage) for older snapshots.
//   - When isRunning is true, adds in-flight streamed tokens on top so the top-edge
//     progress bar advances smoothly while generating.
//   - When turns exist without harness Usage, estimates from transcript text with
//     IsEstimated = true.
//
// Denominator:
//   - Determined by the active model's max context window: runtime-reported
//     ContextWindow (unless the user switched models since the last turn), then
//     ModelInfo.ContextWindow from HostState.Harnesses (adapter native + online
//     models.dev/OpenRouter/LiteLLM catalog), then built-in offline lookup.
func ComputeSessionContextUsage(
	harness protocol.HarnessKind,
	modelID string,
	harnesses []protocol.HarnessInfo,
	tl *SessionTimeline,
	isRunning bool,
) *ContextWindowUsage {
	activeModel := strings.TrimSpace(modelID)

	var (
		latestCompleted *TurnSummary
		activeTurn      *TurnSummary
		activeTurnID    string
	)
	if tl != nil && len(tl.Turns) > 0 {
		latestCompleted, activeTurn, activeTurnID = selectContextTurns(tl)
	}

	var (
		baseUsed    int64
		usageWindow int64
		usageModel  string
		hasExact    bool
	)
	if latestCompleted != nil {
		usageModel = strings.TrimSpace(latestCompleted.Model)
		if latestCompleted.Usage != nil {
			u := *latestCompleted.Usage
			if u.ContextWindow > 0 {
				usageWindow = u.ContextWindow
			}
			if u.ContextTokens > 0 {
				baseUsed = u.ContextTokens
				hasExact = true
			} else if eff := protocol.EffectiveTotalTokens(harness, u); eff > 0 {
				baseUsed = eff
				hasExact = true
			}
		}
	}

	effectiveModel := activeModel
	if effectiveModel == "" {
		effectiveModel = usageModel
	}
	if effectiveModel == "" {
		effectiveModel = defaultModelIDForHarness(harness, harnesses)
	}

	maxTokens := ResolveModelContextWindow(harness, activeModel, harnesses, usageWindow, usageModel)
	if maxTokens <= 0 {
		return nil
	}

	used := baseUsed
	isEstimated := false
	isLive := false

	if isRunning && activeTurn != nil {
		liveDelta := activeTurn.EstimatedOutputTokens
		if liveDelta <= 0 && activeTurn.StreamedTokenUnits > 0 {
			liveDelta = TokenUnitsToCount(activeTurn.StreamedTokenUnits)
		}
		if baseUsed == 0 {
			liveDelta += estimateTurnPromptTokens(tl, activeTurnID)
		}
		if liveDelta > 0 {
			used += liveDelta
			isLive = true
			if !hasExact {
				isEstimated = true
			}
		}
	} else if !hasExact && tl != nil && len(tl.Messages) > 0 {
		if est := estimateTranscriptTokens(tl); est > 0 {
			used = est
			isEstimated = true
		}
	}

	return BuildContextWindowUsage(used, maxTokens, effectiveModel, isEstimated, isLive)
}

// ResolveModelContextWindow resolves the denominator (maximum context window in
// tokens) for the currently selected model. When the user switches models after
// a previous turn, the newly selected model's catalog/built-in limit takes
// precedence over the previous turn's runtime ContextWindow.
func ResolveModelContextWindow(
	harness protocol.HarnessKind,
	activeModelID string,
	harnesses []protocol.HarnessInfo,
	usageWindow int64,
	usageModelID string,
) int64 {
	active := strings.TrimSpace(activeModelID)
	prevModel := strings.TrimSpace(usageModelID)
	modelSwitched := active != "" && prevModel != "" && !sameModelIdentity(active, prevModel)

	if !modelSwitched && usageWindow > 0 {
		return usageWindow
	}

	targetModel := active
	if targetModel == "" {
		targetModel = prevModel
	}
	if targetModel != "" {
		if w := lookupHarnessCatalogContextWindow(harness, targetModel, harnesses); w > 0 {
			return w
		}
		if w := protocol.LookupModelContextWindow(targetModel); w > 0 {
			return w
		}
	}
	if active == "" {
		if w := lookupDefaultHarnessContextWindow(harness, harnesses); w > 0 {
			return w
		}
	}
	if usageWindow > 0 {
		return usageWindow
	}
	return 0
}

func selectContextTurns(tl *SessionTimeline) (latestCompleted *TurnSummary, activeTurn *TurnSummary, activeTurnID string) {
	// Determine deterministic chronological order of turns from message sequence
	// plus CompletedSeq / StartedAt timestamps.
	turnOrderSeq := make(map[string]uint64, len(tl.Turns))
	for _, msg := range tl.Messages {
		tid := strings.TrimSpace(msg.TurnID)
		if tid == "" {
			continue
		}
		if msg.Seq > turnOrderSeq[tid] {
			turnOrderSeq[tid] = msg.Seq
		}
	}

	keys := make([]string, 0, len(tl.Turns))
	for k := range tl.Turns {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var bestDoneScore uint64
	var bestDoneIdx = -1
	var bestActiveScore uint64
	var bestActiveIdx = -1

	for idx, tid := range keys {
		ts := tl.Turns[tid]
		score := ts.CompletedSeq
		if score == 0 {
			score = turnOrderSeq[tid]
		}
		if ts.Completed {
			if ts.Usage != nil {
				if bestDoneIdx < 0 || score > bestDoneScore || (score == bestDoneScore && ts.LastTokenAt.After(tl.Turns[keys[bestDoneIdx]].LastTokenAt)) {
					bestDoneIdx = idx
					bestDoneScore = score
				}
			}
		} else {
			if bestActiveIdx < 0 || score > bestActiveScore || (score == bestActiveScore && ts.StartedAt.After(tl.Turns[keys[bestActiveIdx]].StartedAt)) {
				bestActiveIdx = idx
				bestActiveScore = score
			}
		}
	}

	if bestDoneIdx >= 0 {
		cp := tl.Turns[keys[bestDoneIdx]]
		latestCompleted = &cp
	}
	if bestActiveIdx >= 0 {
		cp := tl.Turns[keys[bestActiveIdx]]
		activeTurn = &cp
		activeTurnID = keys[bestActiveIdx]
	}
	return latestCompleted, activeTurn, activeTurnID
}

func lookupHarnessCatalogContextWindow(harness protocol.HarnessKind, modelID string, harnesses []protocol.HarnessInfo) int64 {
	if len(harnesses) == 0 || strings.TrimSpace(modelID) == "" {
		return 0
	}
	// Prefer matching harness first.
	for _, h := range harnesses {
		if harness != "" && h.Kind != harness {
			continue
		}
		for _, m := range h.Models {
			if m.ContextWindow > 0 && sameModelIdentity(m.ID, modelID) {
				return m.ContextWindow
			}
		}
	}
	// Fallback across other harnesses in case a session switched harnesses or model IDs overlap.
	for _, h := range harnesses {
		for _, m := range h.Models {
			if m.ContextWindow > 0 && sameModelIdentity(m.ID, modelID) {
				return m.ContextWindow
			}
		}
	}
	return 0
}

func defaultModelIDForHarness(harness protocol.HarnessKind, harnesses []protocol.HarnessInfo) string {
	for _, h := range harnesses {
		if h.Kind != harness || len(h.Models) == 0 {
			continue
		}
		for _, m := range h.Models {
			if m.Default && strings.TrimSpace(m.ID) != "" {
				return strings.TrimSpace(m.ID)
			}
		}
		return strings.TrimSpace(h.Models[0].ID)
	}
	return ""
}

func lookupDefaultHarnessContextWindow(harness protocol.HarnessKind, harnesses []protocol.HarnessInfo) int64 {
	for _, h := range harnesses {
		if h.Kind != harness || len(h.Models) == 0 {
			continue
		}
		for _, m := range h.Models {
			if m.Default {
				if m.ContextWindow > 0 {
					return m.ContextWindow
				}
				return protocol.LookupModelContextWindow(m.ID)
			}
		}
		if h.Models[0].ContextWindow > 0 {
			return h.Models[0].ContextWindow
		}
		return protocol.LookupModelContextWindow(h.Models[0].ID)
	}
	return 0
}

func sameModelIdentity(a, b string) bool {
	na := normalizeContextModelKey(a)
	nb := normalizeContextModelKey(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	return baseModelSlug(na) == baseModelSlug(nb)
}

func normalizeContextModelKey(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexAny(s, ":@"); idx > 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

func baseModelSlug(norm string) string {
	if idx := strings.LastIndex(norm, "/"); idx >= 0 && idx+1 < len(norm) {
		norm = norm[idx+1:]
	}
	if strings.HasPrefix(norm, "claude-") {
		norm = strings.ReplaceAll(norm, ".", "-")
	}
	return norm
}

func estimateTurnPromptTokens(tl *SessionTimeline, turnID string) int64 {
	if tl == nil || turnID == "" {
		return 0
	}
	var units int64
	for _, m := range tl.Messages {
		if m.TurnID == turnID && m.Role == protocol.RoleUser && m.Content != "" {
			units += EstimateTokenUnits(m.Content)
		}
	}
	return TokenUnitsToCount(units)
}

func estimateTranscriptTokens(tl *SessionTimeline) int64 {
	if tl == nil {
		return 0
	}
	var units int64
	for _, m := range tl.Messages {
		if m.Content != "" {
			units += EstimateTokenUnits(m.Content)
		}
	}
	for _, tb := range tl.Thoughts {
		if tb.Content != "" {
			units += EstimateTokenUnits(tb.Content)
		}
	}
	return TokenUnitsToCount(units)
}

// FormatContextUsagePercent formats a context percentage concisely (e.g. "0%",
// "4.2%", "24%", "95%").
func FormatContextUsagePercent(percent float64) string {
	if math.IsNaN(percent) || math.IsInf(percent, 0) || percent <= 0 {
		return "0%"
	}
	if percent < 9.95 {
		return trimCompactDecimal(fmt.Sprintf("%.1f", percent)) + "%"
	}
	return fmt.Sprintf("%.0f%%", percent)
}

// FormatContextUsagePercentReadout formats the concise percentage-only readout
// rendered beside the composer top-edge context bar (e.g. "0%", "4.2%", "24%",
// "~62%", "95%"). Full token counts remain available in the expandable detail
// drawer and tooltip.
func FormatContextUsagePercentReadout(u *ContextWindowUsage) string {
	if !u.Valid() {
		return ""
	}
	prefix := ""
	if u.IsEstimated && u.UsedTokens > 0 {
		prefix = "~"
	}
	return prefix + FormatContextUsagePercent(u.Percent)
}

// FormatContextUsageCompact formats the OMP-style compact context usage readout
// using locale-appropriate token units (万/亿 for zh*, K/M/B for en*):
// e.g. "24% · 4.82万/20万" (zh-CN), "24% · 48.2K/200K" (en-US).
func FormatContextUsageCompact(u *ContextWindowUsage, locale string) string {
	if !u.Valid() {
		return ""
	}
	prefix := ""
	if u.IsEstimated && u.UsedTokens > 0 {
		prefix = "~"
	}
	pct := FormatContextUsagePercent(u.Percent)
	usedStr := FormatCompactTokensForLocale(u.UsedTokens, locale)
	maxStr := FormatCompactTokensForLocale(u.MaxTokens, locale)
	return fmt.Sprintf("%s%s · %s%s/%s", prefix, pct, prefix, usedStr, maxStr)
}
