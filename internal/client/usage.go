package client

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// UsageAutoRefreshInterval is the canonical periodic auto-refresh interval
	// for visible Usage statistics screens across Desktop and Mobile frontends.
	UsageAutoRefreshInterval = 2 * time.Minute

	maxUsageSummaryConcurrency = 8
	maxUsageRecentSessions     = 20
)

// GetUsageSummary fetches local Skein usage statistics from a single connected host
// via `usage.summary`, normalizing the range parameter, stamping host provenance,
// and ensuring non-nil breakdown slices.
func (p *Pool) GetUsageSummary(
	ctx context.Context,
	hostID string,
	params protocol.UsageSummaryParams,
) (protocol.UsageSummaryResult, error) {
	rng, err := protocol.NormalizeUsageRange(params.Range)
	if err != nil {
		return protocol.UsageSummaryResult{}, err
	}
	params.Range = rng
	params.Harness = protocol.HarnessKind(strings.TrimSpace(string(params.Harness)))
	params.ProjectID = strings.TrimSpace(params.ProjectID)

	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.UsageSummaryResult{}, err
	}

	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodUsageSummary, params, &raw); err != nil {
		return protocol.UsageSummaryResult{}, err
	}

	var out protocol.UsageSummaryResult
	if err := decodeSingleOrWrapped(raw, "summary", &out); err != nil {
		return protocol.UsageSummaryResult{}, err
	}

	out.HostID = trimmedHostID
	if out.Range == "" {
		out.Range = params.Range
	}
	normalizeUsageSummaryResult(&out, trimmedHostID)
	return out, nil
}

// GetAllHostsUsageSummary fetches local Skein usage statistics across all currently
// connected hosts in host registration order and merges them deterministically.
func (p *Pool) GetAllHostsUsageSummary(
	ctx context.Context,
	params protocol.UsageSummaryParams,
) (protocol.UsageSummaryResult, error) {
	rng, err := protocol.NormalizeUsageRange(params.Range)
	if err != nil {
		return protocol.UsageSummaryResult{}, err
	}
	params.Range = rng
	params.Harness = protocol.HarnessKind(strings.TrimSpace(string(params.Harness)))
	params.ProjectID = strings.TrimSpace(params.ProjectID)

	p.mu.RLock()
	hostIDs := make([]string, 0, len(p.hostOrder))
	for _, id := range p.hostOrder {
		if e, ok := p.hosts[id]; ok && e.conn != nil {
			hostIDs = append(hostIDs, id)
		}
	}
	p.mu.RUnlock()

	if len(hostIDs) == 0 {
		now := time.Now().UTC()
		return emptyUsageSummaryResult(params.Range, now), nil
	}
	if len(hostIDs) == 1 {
		return p.GetUsageSummary(ctx, hostIDs[0], params)
	}

	results := make([]protocol.UsageSummaryResult, len(hostIDs))
	errs := make([]error, len(hostIDs))
	sem := make(chan struct{}, min(len(hostIDs), maxUsageSummaryConcurrency))
	var wg sync.WaitGroup

	for i, hid := range hostIDs {
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			defer recoverBackgroundPanic("GetAllHostsUsageSummary")
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[idx] = ctx.Err()
				return
			}
			res, callErr := p.GetUsageSummary(ctx, id, params)
			if callErr != nil {
				errs[idx] = callErr
				return
			}
			results[idx] = res
		}(i, hid)
	}
	wg.Wait()

	summaries := make([]protocol.UsageSummaryResult, 0, len(hostIDs))
	var firstErr error
	for i := range hostIDs {
		if errs[i] != nil {
			if firstErr == nil {
				firstErr = errs[i]
			}
			continue
		}
		summaries = append(summaries, results[i])
	}
	if len(summaries) == 0 {
		return protocol.UsageSummaryResult{}, firstErr
	}

	return MergeUsageSummaries(params.Range, params.TimezoneOffsetMinutes, time.Now().UTC(), summaries...), nil
}

// MergeUsageSummaries deterministically merges one or more per-host UsageSummaryResult
// payloads into a unified rollup with recomputed cache hit rate, breakdown shares,
// canonical sorting, and bounded recent session history.
func MergeUsageSummaries(
	rng protocol.UsageRange,
	tzOffsetMinutes int,
	now time.Time,
	results ...protocol.UsageSummaryResult,
) protocol.UsageSummaryResult {
	_ = tzOffsetMinutes // Daily points are already bucketed in the requested local timezone by each host.
	if norm, err := protocol.NormalizeUsageRange(rng); err == nil {
		rng = norm
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	out := emptyUsageSummaryResult(rng, now)
	if len(results) == 0 {
		return out
	}
	if len(results) == 1 {
		out.HostID = strings.TrimSpace(results[0].HostID)
	}

	type modelKey struct {
		model   string
		harness protocol.HarnessKind
	}

	modelMap := make(map[modelKey]*protocol.UsageModelBreakdown)
	harnessMap := make(map[protocol.HarnessKind]*protocol.UsageHarnessBreakdown)
	projectMap := make(map[string]*protocol.UsageProjectBreakdown)
	dailyMap := make(map[string]*protocol.UsageDailyPoint)
	var recent []protocol.UsageRecentSession

	var (
		earliestFrom    time.Time
		latestSyncedAt  time.Time
		totalCacheDenom float64
	)

	for _, r := range results {
		rHostID := strings.TrimSpace(r.HostID)
		if r.From != nil && !r.From.IsZero() {
			fromUTC := r.From.UTC()
			if earliestFrom.IsZero() || fromUTC.Before(earliestFrom) {
				earliestFrom = fromUTC
			}
		}
		out.PricingSource = mergePricingSource(out.PricingSource, r.PricingSource)
		if r.PricingSyncedAt != nil && !r.PricingSyncedAt.IsZero() {
			ts := r.PricingSyncedAt.UTC()
			if latestSyncedAt.IsZero() || ts.After(latestSyncedAt) {
				latestSyncedAt = ts
			}
		}

		// Totals accumulation.
		out.Totals.Turns += r.Totals.Turns
		out.Totals.Sessions += r.Totals.Sessions
		out.Totals.InputTokens += r.Totals.InputTokens
		out.Totals.OutputTokens += r.Totals.OutputTokens
		out.Totals.ReasoningTokens += r.Totals.ReasoningTokens
		out.Totals.CachedTokens += r.Totals.CachedTokens
		out.Totals.CacheWriteTokens += r.Totals.CacheWriteTokens
		out.Totals.TotalTokens += r.Totals.TotalTokens
		out.Totals.CostUSD += r.Totals.CostUSD
		out.Totals.ReportedCostUSD += r.Totals.ReportedCostUSD
		out.Totals.EstimatedCostUSD += r.Totals.EstimatedCostUSD
		out.Totals.UnpricedTurns += r.Totals.UnpricedTurns
		totalCacheDenom += estimateHostCacheContextDenom(r)

		// ByModel merge keyed by (model, harness).
		for _, m := range r.ByModel {
			key := modelKey{
				model:   strings.TrimSpace(m.Model),
				harness: protocol.HarnessKind(strings.TrimSpace(string(m.Harness))),
			}
			acc, exists := modelMap[key]
			if !exists {
				cp := protocol.UsageModelBreakdown{
					Model:                  key.model,
					DisplayName:            strings.TrimSpace(m.DisplayName),
					Provider:               strings.TrimSpace(m.Provider),
					Brand:                  m.Brand,
					Harness:                key.harness,
					CostSource:             protocol.CombineCostSources("", m.CostSource),
					InputPricePerMTok:      m.InputPricePerMTok,
					OutputPricePerMTok:     m.OutputPricePerMTok,
					CacheReadPricePerMTok:  m.CacheReadPricePerMTok,
					CacheWritePricePerMTok: m.CacheWritePricePerMTok,
					PricingSource:          strings.TrimSpace(m.PricingSource),
					LastUsedAt:             m.LastUsedAt,
				}
				acc = &cp
				modelMap[key] = acc
			} else {
				if acc.DisplayName == "" {
					acc.DisplayName = strings.TrimSpace(m.DisplayName)
				}
				if acc.Provider == "" {
					acc.Provider = strings.TrimSpace(m.Provider)
				}
				if acc.Brand == "" {
					acc.Brand = m.Brand
				}
				if (m.InputPricePerMTok > 0 || m.OutputPricePerMTok > 0) &&
					((acc.InputPricePerMTok <= 0 && acc.OutputPricePerMTok <= 0) ||
						pricingSourceRank(m.PricingSource) > pricingSourceRank(acc.PricingSource)) {
					acc.InputPricePerMTok = m.InputPricePerMTok
					acc.OutputPricePerMTok = m.OutputPricePerMTok
					acc.CacheReadPricePerMTok = m.CacheReadPricePerMTok
					acc.CacheWritePricePerMTok = m.CacheWritePricePerMTok
					acc.PricingSource = strings.TrimSpace(m.PricingSource)
				}
				acc.CostSource = protocol.CombineCostSources(acc.CostSource, m.CostSource)
				if m.LastUsedAt.After(acc.LastUsedAt) {
					acc.LastUsedAt = m.LastUsedAt
				}
			}
			acc.Turns += m.Turns
			acc.Sessions += m.Sessions
			acc.InputTokens += m.InputTokens
			acc.OutputTokens += m.OutputTokens
			acc.ReasoningTokens += m.ReasoningTokens
			acc.CachedTokens += m.CachedTokens
			acc.CacheWriteTokens += m.CacheWriteTokens
			acc.TotalTokens += m.TotalTokens
			acc.CostUSD += m.CostUSD
		}

		// ByHarness merge keyed by harness.
		for _, h := range r.ByHarness {
			key := protocol.HarnessKind(strings.TrimSpace(string(h.Harness)))
			acc, exists := harnessMap[key]
			if !exists {
				cp := protocol.UsageHarnessBreakdown{
					Harness: key,
					Brand:   h.Brand,
				}
				acc = &cp
				harnessMap[key] = acc
			} else if acc.Brand == "" {
				acc.Brand = h.Brand
			}
			acc.Turns += h.Turns
			acc.Sessions += h.Sessions
			acc.TotalTokens += h.TotalTokens
			acc.CostUSD += h.CostUSD
		}

		// ByProject merge keyed by project_id (falling back to project_name).
		for _, pr := range r.ByProject {
			pid := strings.TrimSpace(pr.ProjectID)
			pname := strings.TrimSpace(pr.ProjectName)
			key := pid
			if key == "" {
				key = pname
			}
			acc, exists := projectMap[key]
			if !exists {
				cp := protocol.UsageProjectBreakdown{
					ProjectID:   pid,
					ProjectName: pname,
				}
				acc = &cp
				projectMap[key] = acc
			} else {
				if acc.ProjectID == "" {
					acc.ProjectID = pid
				}
				if acc.ProjectName == "" {
					acc.ProjectName = pname
				}
			}
			acc.Turns += pr.Turns
			acc.Sessions += pr.Sessions
			acc.TotalTokens += pr.TotalTokens
			acc.CostUSD += pr.CostUSD
		}

		// Daily merge keyed by YYYY-MM-DD date.
		for _, d := range r.Daily {
			date := strings.TrimSpace(d.Date)
			if date == "" {
				continue
			}
			acc, exists := dailyMap[date]
			if !exists {
				cp := protocol.UsageDailyPoint{Date: date}
				acc = &cp
				dailyMap[date] = acc
			}
			acc.Turns += d.Turns
			acc.InputTokens += d.InputTokens
			acc.OutputTokens += d.OutputTokens
			acc.CachedTokens += d.CachedTokens
			acc.TotalTokens += d.TotalTokens
			acc.CostUSD += d.CostUSD
		}

		// RecentSessions concatenation.
		for _, rs := range r.RecentSessions {
			cp := rs
			if strings.TrimSpace(cp.HostID) == "" && rHostID != "" {
				cp.HostID = rHostID
			}
			if cp.Brand == "" && (strings.TrimSpace(cp.Model) != "" || cp.Harness != "") {
				cp.Brand = protocol.ResolveModelBrand(cp.Model, "", "", cp.Harness)
			}
			recent = append(recent, cp)
		}
	}

	if !earliestFrom.IsZero() {
		cp := earliestFrom
		out.From = &cp
	}
	if !latestSyncedAt.IsZero() {
		cp := latestSyncedAt
		out.PricingSyncedAt = &cp
	}

	if out.Totals.CachedTokens > 0 && totalCacheDenom > 0 {
		out.Totals.CacheHitRate = computeShare(float64(out.Totals.CachedTokens), totalCacheDenom)
	}

	// Finalize ByModel.
	var modelTokenSum int64
	var modelCostSum float64
	out.ByModel = make([]protocol.UsageModelBreakdown, 0, len(modelMap))
	for _, acc := range modelMap {
		if acc.Brand == "" && (acc.Model != "" || acc.DisplayName != "" || acc.Provider != "" || acc.Harness != "") {
			acc.Brand = protocol.ResolveModelBrand(acc.Model, acc.DisplayName, acc.Provider, acc.Harness)
		}
		modelTokenSum += acc.TotalTokens
		modelCostSum += acc.CostUSD
		out.ByModel = append(out.ByModel, *acc)
	}
	modelTokenDenom := out.Totals.TotalTokens
	if modelTokenDenom <= 0 {
		modelTokenDenom = modelTokenSum
	}
	modelCostDenom := out.Totals.CostUSD
	if modelCostDenom <= 0 {
		modelCostDenom = modelCostSum
	}
	for i := range out.ByModel {
		out.ByModel[i].TokenShare = computeShare(float64(out.ByModel[i].TotalTokens), float64(modelTokenDenom))
		out.ByModel[i].CostShare = computeShare(out.ByModel[i].CostUSD, modelCostDenom)
	}
	sort.Slice(out.ByModel, func(i, j int) bool {
		a, b := out.ByModel[i], out.ByModel[j]
		if a.CostUSD != b.CostUSD {
			return a.CostUSD > b.CostUSD
		}
		if a.TotalTokens != b.TotalTokens {
			return a.TotalTokens > b.TotalTokens
		}
		if a.Turns != b.Turns {
			return a.Turns > b.Turns
		}
		if a.Model != b.Model {
			return a.Model < b.Model
		}
		return a.Harness < b.Harness
	})

	// Finalize ByHarness.
	var harnessTokenSum int64
	var harnessCostSum float64
	out.ByHarness = make([]protocol.UsageHarnessBreakdown, 0, len(harnessMap))
	for _, acc := range harnessMap {
		if acc.Brand == "" && acc.Harness != "" {
			acc.Brand = protocol.ResolveHarnessBrand(acc.Harness)
		}
		harnessTokenSum += acc.TotalTokens
		harnessCostSum += acc.CostUSD
		out.ByHarness = append(out.ByHarness, *acc)
	}
	harnessTokenDenom := out.Totals.TotalTokens
	if harnessTokenDenom <= 0 {
		harnessTokenDenom = harnessTokenSum
	}
	harnessCostDenom := out.Totals.CostUSD
	if harnessCostDenom <= 0 {
		harnessCostDenom = harnessCostSum
	}
	for i := range out.ByHarness {
		out.ByHarness[i].TokenShare = computeShare(float64(out.ByHarness[i].TotalTokens), float64(harnessTokenDenom))
		out.ByHarness[i].CostShare = computeShare(out.ByHarness[i].CostUSD, harnessCostDenom)
	}
	sort.Slice(out.ByHarness, func(i, j int) bool {
		a, b := out.ByHarness[i], out.ByHarness[j]
		if a.CostUSD != b.CostUSD {
			return a.CostUSD > b.CostUSD
		}
		if a.TotalTokens != b.TotalTokens {
			return a.TotalTokens > b.TotalTokens
		}
		return a.Harness < b.Harness
	})

	// Finalize ByProject.
	var projectTokenSum int64
	out.ByProject = make([]protocol.UsageProjectBreakdown, 0, len(projectMap))
	for _, acc := range projectMap {
		projectTokenSum += acc.TotalTokens
		out.ByProject = append(out.ByProject, *acc)
	}
	projectTokenDenom := out.Totals.TotalTokens
	if projectTokenDenom <= 0 {
		projectTokenDenom = projectTokenSum
	}
	for i := range out.ByProject {
		out.ByProject[i].TokenShare = computeShare(float64(out.ByProject[i].TotalTokens), float64(projectTokenDenom))
	}
	sort.Slice(out.ByProject, func(i, j int) bool {
		a, b := out.ByProject[i], out.ByProject[j]
		if a.CostUSD != b.CostUSD {
			return a.CostUSD > b.CostUSD
		}
		if a.TotalTokens != b.TotalTokens {
			return a.TotalTokens > b.TotalTokens
		}
		if a.ProjectName != b.ProjectName {
			return a.ProjectName < b.ProjectName
		}
		return a.ProjectID < b.ProjectID
	})

	// Finalize Daily sorted ascending by Date.
	out.Daily = make([]protocol.UsageDailyPoint, 0, len(dailyMap))
	for _, acc := range dailyMap {
		out.Daily = append(out.Daily, *acc)
	}
	sort.Slice(out.Daily, func(i, j int) bool {
		return out.Daily[i].Date < out.Daily[j].Date
	})

	// Finalize RecentSessions sorted by LastUsedAt DESC and capped at 20.
	sort.Slice(recent, func(i, j int) bool {
		a, b := recent[i], recent[j]
		if !a.LastUsedAt.Equal(b.LastUsedAt) {
			return a.LastUsedAt.After(b.LastUsedAt)
		}
		if a.CostUSD != b.CostUSD {
			return a.CostUSD > b.CostUSD
		}
		if a.TotalTokens != b.TotalTokens {
			return a.TotalTokens > b.TotalTokens
		}
		if a.HostID != b.HostID {
			return a.HostID < b.HostID
		}
		return a.SessionID < b.SessionID
	})
	if len(recent) > maxUsageRecentSessions {
		recent = recent[:maxUsageRecentSessions]
	}
	if recent == nil {
		recent = []protocol.UsageRecentSession{}
	}
	out.RecentSessions = recent

	return out
}

// FormatCompactTokens formats a token count into a compact human-readable label
// shared across desktop and mobile surfaces (e.g. "0", "842", "1.2K", "48.5K",
// "999K", "1.25M", "14.2M", "1.12B"). Negative values are clamped to 0.
func FormatCompactTokens(n int64) string {
	if n <= 0 {
		return "0"
	}
	if n < 1_000 {
		return strconv.FormatInt(n, 10)
	}
	if n < 1_000_000 {
		v := float64(n) / 1_000.0
		if v >= 999.5 {
			return formatCompactMillions(float64(n) / 1_000_000.0)
		}
		if v >= 99.95 {
			return fmt.Sprintf("%.0fK", v)
		}
		return trimCompactDecimal(fmt.Sprintf("%.1f", v)) + "K"
	}
	if n < 1_000_000_000 {
		return formatCompactMillions(float64(n) / 1_000_000.0)
	}
	return formatCompactBillions(float64(n) / 1_000_000_000.0)
}

// FormatCompactTokensForLocale formats a token count using locale-appropriate
// compact units: Chinese locales (`zh*`) use 万 (10^4) and 亿 (10^8), while
// other locales use K / M / B via FormatCompactTokens.
func FormatCompactTokensForLocale(n int64, locale string) string {
	if !isChineseLocaleTag(locale) {
		return FormatCompactTokens(n)
	}
	if n <= 0 {
		return "0"
	}
	if n < 10_000 {
		return strconv.FormatInt(n, 10)
	}
	if n < 100_000_000 {
		v := float64(n) / 10_000.0
		if v >= 9999.5 {
			return formatCompactYi(float64(n) / 100_000_000.0)
		}
		if v >= 99.95 {
			return fmt.Sprintf("%.0f万", v)
		}
		if v >= 9.995 {
			return trimCompactDecimal(fmt.Sprintf("%.1f", v)) + "万"
		}
		return trimCompactDecimal(fmt.Sprintf("%.2f", v)) + "万"
	}
	return formatCompactYi(float64(n) / 100_000_000.0)
}

func formatCompactYi(v float64) string {
	if v >= 99.95 {
		return fmt.Sprintf("%.0f亿", v)
	}
	if v >= 9.995 {
		return trimCompactDecimal(fmt.Sprintf("%.1f", v)) + "亿"
	}
	return trimCompactDecimal(fmt.Sprintf("%.2f", v)) + "亿"
}

func isChineseLocaleTag(locale string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh")
}

func formatCompactMillions(v float64) string {
	if v >= 999.5 {
		return formatCompactBillions(v / 1_000.0)
	}
	if v >= 99.95 {
		return fmt.Sprintf("%.0fM", v)
	}
	if v >= 9.995 {
		return trimCompactDecimal(fmt.Sprintf("%.1f", v)) + "M"
	}
	return trimCompactDecimal(fmt.Sprintf("%.2f", v)) + "M"
}

func formatCompactBillions(v float64) string {
	if v >= 99.95 {
		return fmt.Sprintf("%.0fB", v)
	}
	if v >= 9.995 {
		return trimCompactDecimal(fmt.Sprintf("%.1f", v)) + "B"
	}
	return trimCompactDecimal(fmt.Sprintf("%.2f", v)) + "B"
}

func trimCompactDecimal(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}

// FormatCostUSD formats a USD spend figure with provenance-aware zero handling:
//   - <= 0 (or NaN/Inf): "—" when costSource is "unknown", otherwise "$0.00"
//   - < 0.01: 4 decimal places (e.g. "$0.0042")
//   - < 1000: 2 decimal places (e.g. "$12.48")
//   - >= 1000: comma-grouped with 2 decimal places (e.g. "$1,234.56")
func FormatCostUSD(usd float64, costSource string) string {
	if math.IsNaN(usd) || math.IsInf(usd, 0) || usd <= 0 {
		if strings.ToLower(strings.TrimSpace(costSource)) == protocol.UsageCostSourceUnknown {
			return "—"
		}
		return "$0.00"
	}
	if usd < 0.01 {
		return fmt.Sprintf("$%.4f", usd)
	}
	formatted := fmt.Sprintf("%.2f", usd)
	intPart, fracPart, hasDot := strings.Cut(formatted, ".")
	if len(intPart) > 3 {
		intPart = groupThousands(intPart)
	}
	if hasDot {
		return "$" + intPart + "." + fracPart
	}
	return "$" + intPart
}

// FormatModelRatePerMTok formats input/output USD-per-1M-token rates into a
// compact human-readable label shared across desktop and mobile surfaces
// (e.g. "$3/$15 /1M", "$1.75/$14 /1M", "$0.2/$1.25 /1M").
// Returns "" when both rates are non-positive or non-finite.
func FormatModelRatePerMTok(inPerMTok, outPerMTok float64) string {
	return FormatModelRatePerMTokForLocale(inPerMTok, outPerMTok, "en-US")
}

// FormatModelRatePerMTokForLocale formats input/output USD-per-1M-token rates
// using locale-appropriate per-million unit labels ("/百万" for zh*, "/1M" otherwise).
func FormatModelRatePerMTokForLocale(inPerMTok, outPerMTok float64, locale string) string {
	if math.IsNaN(inPerMTok) || math.IsInf(inPerMTok, 0) || inPerMTok < 0 {
		inPerMTok = 0
	}
	if math.IsNaN(outPerMTok) || math.IsInf(outPerMTok, 0) || outPerMTok < 0 {
		outPerMTok = 0
	}
	if inPerMTok <= 0 && outPerMTok <= 0 {
		return ""
	}
	unit := " /1M"
	if isChineseLocaleTag(locale) {
		unit = " /百万"
	}
	return formatCompactUSDPrice(inPerMTok) + "/" + formatCompactUSDPrice(outPerMTok) + unit
}

func formatCompactUSDPrice(v float64) string {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return "$0"
	}
	if v < 0.01 {
		return "$" + trimCompactDecimal(fmt.Sprintf("%.4f", v))
	}
	return "$" + trimCompactDecimal(fmt.Sprintf("%.2f", v))
}

func pricingSourceRank(src string) int {
	switch strings.ToLower(strings.TrimSpace(src)) {
	case protocol.UsagePricingSourceOnline:
		return 3
	case protocol.UsagePricingSourceCache:
		return 2
	case protocol.UsagePricingSourceBuiltin:
		return 1
	default:
		return 0
	}
}

func mergePricingSource(a, b string) string {
	if pricingSourceRank(b) > pricingSourceRank(a) {
		return strings.ToLower(strings.TrimSpace(b))
	}
	return strings.ToLower(strings.TrimSpace(a))
}

func groupThousands(digits string) string {
	n := len(digits)
	if n <= 3 {
		return digits
	}
	var b strings.Builder
	b.Grow(n + (n-1)/3)
	rem := n % 3
	if rem > 0 {
		b.WriteString(digits[:rem])
		if rem < n {
			b.WriteByte(',')
		}
	}
	for i := rem; i < n; i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

func emptyUsageSummaryResult(rng protocol.UsageRange, now time.Time) protocol.UsageSummaryResult {
	return protocol.UsageSummaryResult{
		Range:          rng,
		To:             now,
		ByModel:        []protocol.UsageModelBreakdown{},
		ByHarness:      []protocol.UsageHarnessBreakdown{},
		ByProject:      []protocol.UsageProjectBreakdown{},
		Daily:          []protocol.UsageDailyPoint{},
		RecentSessions: []protocol.UsageRecentSession{},
		GeneratedAt:    now,
	}
}

func normalizeUsageSummaryResult(res *protocol.UsageSummaryResult, hostID string) {
	if res == nil {
		return
	}
	if res.ByModel == nil {
		res.ByModel = []protocol.UsageModelBreakdown{}
	}
	for i := range res.ByModel {
		m := &res.ByModel[i]
		if m.Brand == "" && (strings.TrimSpace(m.Model) != "" || strings.TrimSpace(m.DisplayName) != "" || strings.TrimSpace(m.Provider) != "" || m.Harness != "") {
			m.Brand = protocol.ResolveModelBrand(m.Model, m.DisplayName, m.Provider, m.Harness)
		}
	}
	if res.ByHarness == nil {
		res.ByHarness = []protocol.UsageHarnessBreakdown{}
	}
	for i := range res.ByHarness {
		h := &res.ByHarness[i]
		if h.Brand == "" && h.Harness != "" {
			h.Brand = protocol.ResolveHarnessBrand(h.Harness)
		}
	}
	if res.ByProject == nil {
		res.ByProject = []protocol.UsageProjectBreakdown{}
	}
	if res.Daily == nil {
		res.Daily = []protocol.UsageDailyPoint{}
	}
	if res.RecentSessions == nil {
		res.RecentSessions = []protocol.UsageRecentSession{}
	}
	for i := range res.RecentSessions {
		rs := &res.RecentSessions[i]
		if strings.TrimSpace(rs.HostID) == "" && hostID != "" {
			rs.HostID = hostID
		}
		if rs.Brand == "" && (strings.TrimSpace(rs.Model) != "" || rs.Harness != "") {
			rs.Brand = protocol.ResolveModelBrand(rs.Model, "", "", rs.Harness)
		}
	}
}

func estimateHostCacheContextDenom(r protocol.UsageSummaryResult) float64 {
	cached := max(int64(0), r.Totals.CachedTokens)
	if cached == 0 {
		return float64(max(int64(0), r.Totals.InputTokens) + max(int64(0), r.Totals.CacheWriteTokens))
	}
	if r.Totals.CacheHitRate > 0 {
		rate := r.Totals.CacheHitRate
		if rate > 1 {
			rate = 1
		}
		return float64(cached) / rate
	}
	if len(r.ByModel) > 0 {
		var modelInput, modelCached, denom int64
		for _, m := range r.ByModel {
			inTok := max(int64(0), m.InputTokens)
			cRead := max(int64(0), m.CachedTokens)
			cWrite := max(int64(0), m.CacheWriteTokens)
			modelInput += inTok
			modelCached += cRead
			if protocol.HarnessInputTokensIncludesCached(m.Harness) {
				denom += max(inTok, cRead) + cWrite
			} else {
				denom += inTok + cRead + cWrite
			}
		}
		if denom > 0 && modelCached == cached && modelInput == max(int64(0), r.Totals.InputTokens) {
			return float64(denom)
		}
	}
	return float64(max(int64(0), r.Totals.InputTokens) + cached + max(int64(0), r.Totals.CacheWriteTokens))
}

func computeShare(part, total float64) float64 {
	if part <= 0 || total <= 0 {
		return 0
	}
	share := part / total
	if share > 1 {
		return 1
	}
	return share
}
