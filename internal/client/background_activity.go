package client

import (
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

// BackgroundActivitySummary aggregates structured background activities (and
// legacy integer-only fallback counts) for one idle session waiting on async
// commands, timers, subagents, swarm workers, or daemon peer watches.
type BackgroundActivitySummary struct {
	Active              bool
	Items               []protocol.BackgroundActivity
	SubagentCount       int
	ToolCount           int
	CommandCount        int
	TimerCount          int
	PeerWatchCount      int
	SwarmCount          int
	PrimaryKind         protocol.BackgroundActivityKind
	PrimaryTitle        string
	EarliestStartedAtMs int64
	ByToolID            map[string]protocol.BackgroundActivity
	SubagentByToolID    map[string]protocol.BackgroundActivity
	SubagentByChildID   map[string]protocol.BackgroundActivity
}

// ResolveBackgroundActivitySummary computes a deterministic Layer 1 summary of
// live background wait state for sess. Terminal or archived sessions stay inactive.
func ResolveBackgroundActivitySummary(sess protocol.Session) BackgroundActivitySummary {
	if sess.Archived || sess.Status == protocol.SessionStopped || sess.Status == protocol.SessionError {
		return BackgroundActivitySummary{}
	}
	items := protocol.NormalizeBackgroundActivities(sess.BackgroundActivities)
	subCount := max(0, sess.BackgroundSubagents)
	toolCount := max(0, sess.BackgroundTools)
	if len(items) > 0 {
		iSub, iTool := protocol.SummarizeBackgroundActivities(items)
		subCount = max(subCount, iSub)
		toolCount = max(toolCount, iTool)
	}
	if len(items) == 0 && subCount == 0 && toolCount == 0 {
		return BackgroundActivitySummary{}
	}

	out := BackgroundActivitySummary{
		Active:        true,
		Items:         items,
		SubagentCount: subCount,
		ToolCount:     toolCount,
	}

	for _, it := range items {
		switch it.Kind {
		case protocol.BackgroundActivitySubagent:
		case protocol.BackgroundActivitySwarm:
			out.SwarmCount++
		case protocol.BackgroundActivityTimer:
			out.TimerCount++
		case protocol.BackgroundActivityPeerWatch:
			out.PeerWatchCount++
		default:
			out.CommandCount++
		}
		if it.StartedAtMs > 0 && (out.EarliestStartedAtMs == 0 || it.StartedAtMs < out.EarliestStartedAtMs) {
			out.EarliestStartedAtMs = it.StartedAtMs
		}
		if tid := strings.TrimSpace(it.SourceToolID); tid != "" {
			if it.Kind.IsSubagentKind() {
				if out.SubagentByToolID == nil {
					out.SubagentByToolID = make(map[string]protocol.BackgroundActivity)
				}
				if _, exists := out.SubagentByToolID[tid]; !exists {
					out.SubagentByToolID[tid] = it
				}
			} else {
				if out.ByToolID == nil {
					out.ByToolID = make(map[string]protocol.BackgroundActivity)
				}
				if _, exists := out.ByToolID[tid]; !exists {
					out.ByToolID[tid] = it
				}
			}
		}
		if it.Kind.IsSubagentKind() {
			if cid := strings.TrimSpace(it.ChildSessionID); cid != "" {
				if out.SubagentByChildID == nil {
					out.SubagentByChildID = make(map[string]protocol.BackgroundActivity)
				}
				if _, exists := out.SubagentByChildID[cid]; !exists {
					out.SubagentByChildID[cid] = it
				}
			}
		}
	}

	// Pick a calm deterministic primary item: prefer command/timer/peer_watch if
	// present without subagents, or oldest item when multiple items exist.
	if len(items) > 0 {
		primary := items[0]
		out.PrimaryKind = primary.Kind
		out.PrimaryTitle = strings.TrimSpace(primary.Title)
	} else if subCount > 0 {
		out.PrimaryKind = protocol.BackgroundActivitySubagent
	} else {
		out.PrimaryKind = protocol.BackgroundActivityCommand
	}
	return out
}

// ResolveActiveBackgroundToolMap returns tool IDs currently running in the
// background while the parent turn is idle, keyed by SourceToolID (or item ID).
func ResolveActiveBackgroundToolMap(sess protocol.Session) map[string]protocol.BackgroundActivity {
	sum := ResolveBackgroundActivitySummary(sess)
	if !sum.Active || len(sum.Items) == 0 {
		return nil
	}
	var out map[string]protocol.BackgroundActivity
	for _, it := range sum.Items {
		if it.Kind.IsSubagentKind() {
			continue
		}
		key := strings.TrimSpace(it.SourceToolID)
		if key == "" {
			continue
		}
		if out == nil {
			out = make(map[string]protocol.BackgroundActivity)
		}
		if _, exists := out[key]; !exists {
			out[key] = it
		}
	}
	return out
}

// ResolveBackgroundTotalCount returns the total count of active background wait
// items (counting structured items when present, otherwise legacy counters).
func ResolveBackgroundTotalCount(sess protocol.Session) int {
	sum := ResolveBackgroundActivitySummary(sess)
	if !sum.Active {
		return 0
	}
	if len(sum.Items) > 0 {
		return len(sum.Items)
	}
	return sum.SubagentCount + sum.ToolCount
}
