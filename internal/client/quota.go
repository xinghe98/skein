package client

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

// GetUsageQuotas fetches harness-delegated subscription quota snapshots from a single
// connected host via `usage.quotas`, stamps canonical host provenance, projects the
// snapshot onto HostState.UsageQuotas, and notifies reactive subscribers.
func (p *Pool) GetUsageQuotas(
	ctx context.Context,
	hostID string,
	params protocol.UsageQuotasParams,
) (protocol.UsageQuotasResult, error) {
	params.Harness = protocol.HarnessKind(strings.TrimSpace(string(params.Harness)))
	if params.Harness != "" && (!params.Harness.Valid() || params.Harness == protocol.HarnessPTY) {
		return protocol.UsageQuotasResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported harness %q", params.Harness),
			map[string]any{"harness": string(params.Harness)},
		)
	}

	trimmedHostID := strings.TrimSpace(hostID)
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return protocol.UsageQuotasResult{}, err
	}

	var raw json.RawMessage
	if err := conn.Call(ctx, protocol.MethodUsageQuotas, params, &raw); err != nil {
		return protocol.UsageQuotasResult{}, err
	}

	var out protocol.UsageQuotasResult
	if err := decodeSingleOrWrapped(raw, "quotas", &out); err != nil {
		return protocol.UsageQuotasResult{}, err
	}

	updated := false
	p.mu.Lock()
	var hostName string
	if e, ok := p.hosts[trimmedHostID]; ok {
		hostName = strings.TrimSpace(e.state.Host.Name)
		normalizeUsageQuotasResult(&out, trimmedHostID, hostName)
		if params.Harness == "" || e.state.UsageQuotas == nil {
			e.state.UsageQuotas = protocol.CloneUsageQuotasResult(&out)
		} else {
			e.state.UsageQuotas = mergeFilteredHostQuotas(e.state.UsageQuotas, out, params.Harness)
		}
		updated = true
	} else {
		normalizeUsageQuotasResult(&out, trimmedHostID, "")
	}
	p.mu.Unlock()

	if updated {
		p.notifySubscribers()
	}
	return out, nil
}

// GetAllHostsUsageQuotas fetches harness-delegated subscription quotas across all
// currently connected hosts with bounded concurrency and merges them deterministically.
func (p *Pool) GetAllHostsUsageQuotas(
	ctx context.Context,
	params protocol.UsageQuotasParams,
) (protocol.UsageQuotasResult, error) {
	params.Harness = protocol.HarnessKind(strings.TrimSpace(string(params.Harness)))
	if params.Harness != "" && (!params.Harness.Valid() || params.Harness == protocol.HarnessPTY) {
		return protocol.UsageQuotasResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported harness %q", params.Harness),
			map[string]any{"harness": string(params.Harness)},
		)
	}

	p.mu.RLock()
	hostIDs := make([]string, 0, len(p.hostOrder))
	for _, id := range p.hostOrder {
		if e, ok := p.hosts[id]; ok && e.conn != nil {
			hostIDs = append(hostIDs, id)
		}
	}
	p.mu.RUnlock()

	if len(hostIDs) == 0 {
		return emptyUsageQuotasResult(time.Now().UTC()), nil
	}
	if len(hostIDs) == 1 {
		return p.GetUsageQuotas(ctx, hostIDs[0], params)
	}

	results := make([]protocol.UsageQuotasResult, len(hostIDs))
	errs := make([]error, len(hostIDs))
	sem := make(chan struct{}, min(len(hostIDs), maxUsageSummaryConcurrency))
	var wg sync.WaitGroup

	for i, hid := range hostIDs {
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[idx] = ctx.Err()
				return
			}
			res, callErr := p.GetUsageQuotas(ctx, id, params)
			if callErr != nil {
				errs[idx] = callErr
				return
			}
			results[idx] = res
		}(i, hid)
	}
	wg.Wait()

	collected := make([]protocol.UsageQuotasResult, 0, len(hostIDs))
	var firstErr error
	for i := range hostIDs {
		if errs[i] != nil {
			if firstErr == nil {
				firstErr = errs[i]
			}
			continue
		}
		collected = append(collected, results[i])
	}
	if len(collected) == 0 {
		return protocol.UsageQuotasResult{}, firstErr
	}

	return MergeUsageQuotas(time.Now().UTC(), collected...), nil
}

// MergeUsageQuotas deterministically merges one or more per-host UsageQuotasResult
// snapshots with canonical harness ordering (codex -> agy -> omp -> droid -> opencode),
// then host name, then display name, then entry ID, with non-nil slices and OR-ed Refreshing.
func MergeUsageQuotas(now time.Time, results ...protocol.UsageQuotasResult) protocol.UsageQuotasResult {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	out := emptyUsageQuotasResult(now)
	if len(results) == 0 {
		return out
	}
	if len(results) == 1 {
		out.HostID = strings.TrimSpace(results[0].HostID)
	}

	for _, r := range results {
		rHostID := strings.TrimSpace(r.HostID)
		if r.Refreshing {
			out.Refreshing = true
		}
		for _, e := range r.Entries {
			cp := protocol.CloneUsageQuotaEntries([]protocol.UsageQuotaEntry{e})[0]
			if strings.TrimSpace(cp.HostID) == "" && rHostID != "" {
				cp.HostID = rHostID
			}
			if cp.Windows == nil {
				cp.Windows = []protocol.UsageQuotaWindow{}
			}
			if cp.Brand == "" && cp.Harness != "" {
				cp.Brand = protocol.ResolveHarnessBrand(cp.Harness)
			}
			if cp.Refreshing {
				out.Refreshing = true
			}
			out.Entries = append(out.Entries, cp)
		}
	}

	sortUsageQuotaEntries(out.Entries)
	return out
}

// FilterUsageQuotaEntries applies the Layer 1 cross-platform visibility rule shared by
// Desktop and Mobile quota views:
//   - When harnessFilter != "": returns all entries matching harnessFilter (including
//     explicit `unsupported` cards for droid/opencode and `unavailable` cards).
//   - When harnessFilter == "": omits `unavailable` entries (CLI not installed on host)
//     and moves pure `unsupported` cards with 0 windows for droid/opencode into
//     unsupportedHarnesses so the main grid stays uncluttered while surfacing a single
//     transparent footnote.
func FilterUsageQuotaEntries(
	entries []protocol.UsageQuotaEntry,
	harnessFilter protocol.HarnessKind,
) (visible []protocol.UsageQuotaEntry, unsupportedHarnesses []protocol.HarnessKind) {
	visible = []protocol.UsageQuotaEntry{}
	unsupportedHarnesses = []protocol.HarnessKind{}
	if len(entries) == 0 {
		return visible, unsupportedHarnesses
	}

	filter := protocol.HarnessKind(strings.TrimSpace(string(harnessFilter)))
	if filter != "" {
		for _, e := range entries {
			if e.Harness == filter {
				visible = append(visible, protocol.CloneUsageQuotaEntries([]protocol.UsageQuotaEntry{e})[0])
			}
		}
		return visible, unsupportedHarnesses
	}

	seenUnsupported := make(map[protocol.HarnessKind]bool, 2)
	for _, e := range entries {
		if e.Status == protocol.QuotaStatusUnavailable {
			continue
		}
		if (e.Harness == protocol.HarnessDroid || e.Harness == protocol.HarnessOpenCode) &&
			e.Status == protocol.QuotaStatusUnsupported &&
			len(e.Windows) == 0 {
			if !seenUnsupported[e.Harness] {
				seenUnsupported[e.Harness] = true
				unsupportedHarnesses = append(unsupportedHarnesses, e.Harness)
			}
			continue
		}
		visible = append(visible, protocol.CloneUsageQuotaEntries([]protocol.UsageQuotaEntry{e})[0])
	}

	sort.Slice(unsupportedHarnesses, func(i, j int) bool {
		ri, rj := quotaHarnessOrder(unsupportedHarnesses[i]), quotaHarnessOrder(unsupportedHarnesses[j])
		if ri != rj {
			return ri < rj
		}
		return unsupportedHarnesses[i] < unsupportedHarnesses[j]
	})
	return visible, unsupportedHarnesses
}

// FormatQuotaResetCountdown formats the remaining duration until resetsAt into a
// concise bilingual label shared across Desktop and Mobile surfaces:
//   - zh*: "3天 17小时" / "3小时 51分" / "42分钟" / "<1分钟"
//   - en*: "3d 17h" / "3h 51m" / "42m" / "<1m"
//
// Returns "" when resetsAt is zero or has already elapsed relative to now.
func FormatQuotaResetCountdown(resetsAt time.Time, now time.Time, locale string) string {
	if resetsAt.IsZero() {
		return ""
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	d := resetsAt.UTC().Sub(now.UTC())
	if d <= 0 {
		return ""
	}

	zh := isChineseLocaleTag(locale)
	if d < time.Minute {
		if zh {
			return "<1分钟"
		}
		return "<1m"
	}

	totalMinutes := int64(d / time.Minute)
	if totalMinutes >= 24*60 {
		days := totalMinutes / (24 * 60)
		hours := (totalMinutes % (24 * 60)) / 60
		if hours == 0 {
			if zh {
				return fmt.Sprintf("%d天", days)
			}
			return fmt.Sprintf("%dd", days)
		}
		if zh {
			return fmt.Sprintf("%d天 %d小时", days, hours)
		}
		return fmt.Sprintf("%dd %dh", days, hours)
	}
	if totalMinutes >= 60 {
		hours := totalMinutes / 60
		mins := totalMinutes % 60
		if mins == 0 {
			if zh {
				return fmt.Sprintf("%d小时", hours)
			}
			return fmt.Sprintf("%dh", hours)
		}
		if zh {
			return fmt.Sprintf("%d小时 %d分", hours, mins)
		}
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	if zh {
		return fmt.Sprintf("%d分钟", totalMinutes)
	}
	return fmt.Sprintf("%dm", totalMinutes)
}

func emptyUsageQuotasResult(now time.Time) protocol.UsageQuotasResult {
	return protocol.UsageQuotasResult{
		Entries:     []protocol.UsageQuotaEntry{},
		GeneratedAt: now,
	}
}

func normalizeUsageQuotasResult(res *protocol.UsageQuotasResult, hostID, hostName string) {
	if res == nil {
		return
	}
	if hostID != "" {
		res.HostID = hostID
	}
	if res.Entries == nil {
		res.Entries = []protocol.UsageQuotaEntry{}
	}
	for i := range res.Entries {
		e := &res.Entries[i]
		if hostID != "" {
			e.HostID = hostID
		}
		if hostName != "" {
			e.HostName = hostName
		} else if strings.TrimSpace(e.HostName) == "" && hostID != "" {
			e.HostName = hostID
		}
		if e.Windows == nil {
			e.Windows = []protocol.UsageQuotaWindow{}
		}
		if e.Brand == "" && e.Harness != "" {
			e.Brand = protocol.ResolveHarnessBrand(e.Harness)
		}
		e.AccountLabel = protocol.MaskAccountLabel(e.AccountLabel)
		if e.Refreshing {
			res.Refreshing = true
		}
	}
	sortUsageQuotaEntries(res.Entries)
}

func mergeFilteredHostQuotas(
	existing *protocol.UsageQuotasResult,
	incoming protocol.UsageQuotasResult,
	harness protocol.HarnessKind,
) *protocol.UsageQuotasResult {
	merged := protocol.UsageQuotasResult{
		HostID:      incoming.HostID,
		Entries:     []protocol.UsageQuotaEntry{},
		Refreshing:  incoming.Refreshing,
		GeneratedAt: incoming.GeneratedAt,
	}
	if existing != nil {
		if merged.HostID == "" {
			merged.HostID = existing.HostID
		}
		for _, e := range existing.Entries {
			if e.Harness == harness {
				continue
			}
			cp := protocol.CloneUsageQuotaEntries([]protocol.UsageQuotaEntry{e})[0]
			if cp.Refreshing {
				merged.Refreshing = true
			}
			merged.Entries = append(merged.Entries, cp)
		}
	}
	for _, e := range incoming.Entries {
		cp := protocol.CloneUsageQuotaEntries([]protocol.UsageQuotaEntry{e})[0]
		if cp.Refreshing {
			merged.Refreshing = true
		}
		merged.Entries = append(merged.Entries, cp)
	}
	sortUsageQuotaEntries(merged.Entries)
	return &merged
}

func quotaHarnessOrder(kind protocol.HarnessKind) int {
	switch kind {
	case protocol.HarnessCodex:
		return 0
	case protocol.HarnessAntigravity:
		return 1
	case protocol.HarnessOMP:
		return 2
	case protocol.HarnessDroid:
		return 3
	case protocol.HarnessOpenCode:
		return 4
	default:
		return 5
	}
}

func sortUsageQuotaEntries(entries []protocol.UsageQuotaEntry) {
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		ra, rb := quotaHarnessOrder(a.Harness), quotaHarnessOrder(b.Harness)
		if ra != rb {
			return ra < rb
		}
		if a.Harness != b.Harness {
			return a.Harness < b.Harness
		}
		ha, hb := strings.ToLower(strings.TrimSpace(a.HostName)), strings.ToLower(strings.TrimSpace(b.HostName))
		if ha != hb {
			return ha < hb
		}
		if a.HostName != b.HostName {
			return a.HostName < b.HostName
		}
		if a.HostID != b.HostID {
			return a.HostID < b.HostID
		}
		da, db := strings.ToLower(strings.TrimSpace(a.DisplayName)), strings.ToLower(strings.TrimSpace(b.DisplayName))
		if da != db {
			return da < db
		}
		if a.DisplayName != b.DisplayName {
			return a.DisplayName < b.DisplayName
		}
		return a.ID < b.ID
	})
}
