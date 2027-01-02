package gui

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	colleagueVisibleLimit        = 4
	colleagueRingPeriodSec       = 1.45
	colleagueBgRingPeriodSec     = 2.9
	colleagueRingStaticPhase     = -math.Pi / 2.0
	colleagueCompactMaxRunes     = 84
	colleagueWideMaxRunes        = 140
	colleaguePairMinCenterWidth  = float32(460)
	colleagueLedgerMaxBodyHeight = float32(460)
)

func threadSessionSnapshotForBackground(th *threadItem) protocol.Session {
	if th == nil {
		return protocol.Session{}
	}
	return protocol.Session{
		ID:                  th.ID,
		Status:              th.Status,
		Archived:            th.Archived,
		BackgroundSubagents:  th.BackgroundSubagents,
		BackgroundTools:      th.BackgroundTools,
		BackgroundActivities: th.BackgroundActivities,
	}
}

func threadHasBackgroundActivity(th *threadItem) bool {
	if th == nil || th.Archived || th.Status == protocol.SessionStopped || th.Status == protocol.SessionError {
		return false
	}
	return len(th.BackgroundActivities) > 0 || th.BackgroundSubagents > 0 || th.BackgroundTools > 0
}

func threadBackgroundSummary(th *threadItem) client.BackgroundActivitySummary {
	if th == nil {
		return client.BackgroundActivitySummary{}
	}
	return client.ResolveBackgroundActivitySummary(threadSessionSnapshotForBackground(th))
}

func threadActiveBackgroundTools(th *threadItem) map[string]protocol.BackgroundActivity {
	if th == nil || isThreadRunningItem(th) {
		return nil
	}
	return client.ResolveActiveBackgroundToolMap(threadSessionSnapshotForBackground(th))
}

func collectThreadSubagentItems(th *threadItem) []client.ActivityItem {
	var items []client.ActivityItem
	for _, m := range th.Messages {
		if m == nil || m.Role != protocol.RoleAssistant {
			continue
		}
		if m.Activity.HasActivity() && m.Activity.SubagentCount == 0 {
			continue
		}
		sum := resolveMessageActivity(m)
		msgTurnID := strings.TrimSpace(m.TurnID)
		for _, it := range sum.Items {
			if it.Category != client.ActivityCategorySubagent {
				continue
			}
			if strings.TrimSpace(it.TurnID) == "" && msgTurnID != "" {
				it.TurnID = msgTurnID
			}
			items = append(items, it)
		}
	}
	return items
}

func threadBackgroundWaitingIDs(th *threadItem) map[string]bool {
	if th == nil || isThreadRunningItem(th) || !threadHasBackgroundActivity(th) {
		return nil
	}
	sess := threadSessionSnapshotForBackground(th)
	if sess.Archived || sess.Status == protocol.SessionStopped || sess.Status == protocol.SessionError {
		return nil
	}
	items := collectThreadSubagentItems(th)
	if len(items) == 0 {
		return nil
	}
	return client.ResolveBackgroundWaitingDispatchedIDs(sess, items)
}

func threadBackgroundWaitingActivity(th *threadItem, itemID string) (protocol.BackgroundActivity, bool) {
	id := strings.TrimSpace(itemID)
	if th == nil || id == "" || isThreadRunningItem(th) || !threadHasBackgroundActivity(th) {
		return protocol.BackgroundActivity{}, false
	}
	sess := threadSessionSnapshotForBackground(th)
	matched := client.ResolveBackgroundWaitingActivities(sess, collectThreadSubagentItems(th))
	bg, ok := matched[id]
	return bg, ok
}

func (app *App) isSubagentBgWaiting(msg *timelineMessage, sa client.ActivityItem) bool {
	if app == nil {
		return false
	}
	phase := resolveSubagentPhase(sa)
	if phase == "reported" || phase == "failed" {
		return false
	}
	if msg != nil && !msg.Done {
		return false
	}
	th := app.activeThread()
	if th == nil || !threadHasBackgroundActivity(th) || isThreadRunningItem(th) {
		return false
	}
	id := strings.TrimSpace(sa.ID)
	if id == "" {
		return false
	}
	if phase != "dispatched" {
		// Non-dispatched card can only match if explicitly backed by a structured BackgroundActivity.
		_, ok := threadBackgroundWaitingActivity(th, id)
		return ok
	}
	return threadBackgroundWaitingIDs(th)[id]
}

// resolveSubagentPhase returns the canonical collaboration lifecycle phase for a
// subagent item ("pending" | "dispatched" | "working" | "reported" | "failed"),
// falling back gracefully from sa.Status when Collab metadata is absent.
func resolveSubagentPhase(sa client.ActivityItem) string {
	if sa.Collab != nil {
		if p := strings.ToLower(strings.TrimSpace(sa.Collab.Phase)); p != "" {
			return p
		}
	}
	switch client.NormalizeActivityStatus(sa.Status) {
	case "pending":
		return "pending"
	case "failed":
		return "failed"
	case "done":
		return "reported"
	default:
		return "working"
	}
}

// isSubagentLive reports whether a colleague should display an active presence
// ring and live working state. For async spawns (phase == "dispatched"), the
// colleague stays visibly live while the parent turn is still in progress
// (turnActive == true) and settles calmly to "Handed off / 已交接" once the turn ends.
func isSubagentLive(sa client.ActivityItem, turnActive bool) bool {
	phase := resolveSubagentPhase(sa)
	if phase == "pending" || phase == "failed" || phase == "reported" {
		return false
	}
	return phase == "working" || sa.Active || (phase == "dispatched" && turnActive)
}

func isGenericSubagentTitle(raw string) bool {
	base := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.LastIndexAny(base, ":/\\"); idx >= 0 && idx+1 < len(base) {
		base = base[idx+1:]
	}
	base = strings.TrimSpace(strings.TrimPrefix(base, "run "))
	switch base {
	case "", "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
		"task", "agent", "sub_agent", "delegate", "dispatch_agent", "collab_agent", "tool":
		return true
	default:
		return false
	}
}

func colleagueTypeLabel(m locales.Messages, typeCode, typeRaw string) string {
	switch strings.ToLower(strings.TrimSpace(typeCode)) {
	case "generalist":
		return m.CollabTypeGeneralist()
	case "research":
		return m.CollabTypeResearch()
	case "image":
		return m.CollabTypeImage()
	case "reviewer":
		return m.CollabTypeReviewer()
	default:
		return strings.TrimSpace(typeRaw)
	}
}

func colleagueModelLabel(m locales.Messages, modelCode, modelRaw string) string {
	switch strings.ToLower(strings.TrimSpace(modelCode)) {
	case "same":
		return m.CollabModelSame()
	case "pro":
		return "Pro"
	case "flash":
		return "Flash"
	case "flash_lite":
		return "Flash Lite"
	default:
		return strings.TrimSpace(modelRaw)
	}
}

func colleagueWorkspaceLabel(m locales.Messages, wsCode string) string {
	return colleagueWorkspaceLabelForWorkspace(m, wsCode, true)
}

func colleagueWorkspaceLabelForWorkspace(m locales.Messages, wsCode string, isGit bool) string {
	switch strings.ToLower(strings.TrimSpace(wsCode)) {
	case "shared":
		return m.CollabWsShared()
	case "branch":
		if !isGit {
			return ""
		}
		return m.CollabWsBranch()
	case "copy":
		return m.CollabWsCopy()
	default:
		return ""
	}
}

// colleagueTypeCounts counts unnamed subagents per non-generalist TypeCode within
// a turn so duplicate unnamed specialists (e.g. two research subagents) receive
// readable ordinal suffixes.
func colleagueTypeCounts(subs []client.ActivityItem) map[string]int {
	var counts map[string]int
	for _, sa := range subs {
		c := sa.Collab
		if c == nil {
			continue
		}
		if strings.TrimSpace(c.DisplayName) != "" && c.NameSource != "description" {
			continue
		}
		if tc := strings.ToLower(strings.TrimSpace(c.TypeCode)); tc != "" && tc != "generalist" {
			if counts == nil {
				counts = make(map[string]int)
			}
			counts[tc]++
		}
	}
	return counts
}

func colleagueDisplayName(m locales.Messages, sa client.ActivityItem, fallbackIdx int, typeCounts map[string]int) string {
	c := sa.Collab
	if c != nil {
		if dn := strings.TrimSpace(c.DisplayName); dn != "" && c.NameSource != "description" {
			return dn
		}
		tc := strings.ToLower(strings.TrimSpace(c.TypeCode))
		if tc != "" && tc != "generalist" {
			if lbl := colleagueTypeLabel(m, tc, c.TypeRaw); lbl != "" {
				if typeCounts[tc] > 1 && c.Ordinal > 0 {
					return fmt.Sprintf("%s %d", lbl, c.Ordinal)
				}
				return lbl
			}
		}
		if c.Ordinal > 0 {
			return m.CollabUnnamed(c.Ordinal)
		}
	}
	if t := strings.TrimSpace(sa.Title); t != "" && !isGenericSubagentTitle(t) {
		return t
	}
	return m.CollabUnnamed(max(1, fallbackIdx+1))
}

func colleagueMonogram(sa client.ActivityItem, displayName string, fallbackIdx int) string {
	if sa.Collab != nil && strings.TrimSpace(sa.Collab.Monogram) != "" {
		return strings.TrimSpace(sa.Collab.Monogram)
	}
	trimmed := strings.TrimSpace(displayName)
	for _, r := range trimmed {
		if unicode.Is(unicode.Han, r) {
			return string(r)
		}
	}
	var initials []rune
	inWord := false
	for _, r := range trimmed {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				initials = append(initials, unicode.ToUpper(r))
				if len(initials) == 2 {
					return string(initials)
				}
				inWord = true
			}
		} else {
			inWord = false
		}
	}
	if len(initials) > 0 {
		return string(initials)
	}
	return fmt.Sprintf("#%d", max(1, fallbackIdx+1))
}

func colleagueToneIndex(sa client.ActivityItem, fallbackIdx int) int {
	if sa.Collab != nil && (sa.Collab.Ordinal > 0 || sa.Collab.ToneIndex != 0) {
		return sa.Collab.ToneIndex
	}
	return fallbackIdx % 4
}

func colleagueSummary(sa client.ActivityItem, displayName string) string {
	if sa.Collab != nil {
		if sum := strings.TrimSpace(sa.Collab.Summary); sum != "" {
			return sum
		}
	}
	if sum := strings.TrimSpace(sa.Summary); sum != "" && !strings.EqualFold(sum, displayName) && !isGenericSubagentTitle(sum) {
		return sum
	}
	if t := strings.TrimSpace(sa.Title); t != "" && !strings.EqualFold(t, displayName) && !isGenericSubagentTitle(t) {
		return t
	}
	return ""
}

func colleagueHarnessKind(sa client.ActivityItem) protocol.HarnessKind {
	if sa.Collab == nil {
		return ""
	}
	return protocol.HarnessKind(strings.TrimSpace(string(sa.Collab.Harness)))
}

func colleagueEffectiveModel(sa client.ActivityItem) string {
	if sa.Collab == nil {
		return ""
	}
	if md := strings.TrimSpace(sa.Collab.ModelDisplay); md != "" {
		return md
	}
	return strings.TrimSpace(sa.Collab.ModelRaw)
}

func colleagueIsRoleManaged(c *client.SubagentCollab) bool {
	if c == nil {
		return false
	}
	return strings.TrimSpace(c.Role) != "" || strings.TrimSpace(c.ChildSessionID) != ""
}

func colleagueMetaParts(m locales.Messages, sa client.ActivityItem) []string {
	return colleagueMetaPartsForWorkspace(m, sa, true)
}

func colleagueMetaPartsForWorkspace(m locales.Messages, sa client.ActivityItem, isGit bool) []string {
	c := sa.Collab
	if c == nil {
		return nil
	}
	if colleagueIsRoleManaged(c) {
		var parts []string
		if role := strings.TrimSpace(c.Role); role != "" {
			parts = append(parts, role)
		}
		if md := colleagueEffectiveModel(sa); md != "" {
			parts = append(parts, md)
		}
		if ef := strings.TrimSpace(c.Effort); ef != "" {
			parts = append(parts, ef)
		}
		if len(parts) > 0 {
			return parts
		}
	}
	var parts []string
	if ws := colleagueWorkspaceLabelForWorkspace(m, c.WorkspaceCode, isGit); ws != "" {
		parts = append(parts, ws)
	}
	if tp := colleagueTypeLabel(m, c.TypeCode, c.TypeRaw); tp != "" {
		parts = append(parts, tp)
	}
	if md := strings.TrimSpace(c.ModelDisplay); md != "" {
		parts = append(parts, md)
		if ef := strings.TrimSpace(c.Effort); ef != "" {
			parts = append(parts, ef)
		}
	} else if md := colleagueModelLabel(m, c.ModelCode, c.ModelRaw); md != "" {
		parts = append(parts, md)
	}
	return parts
}

func colleagueCompactMetaText(m locales.Messages, sa client.ActivityItem) string {
	return colleagueCompactMetaTextForWorkspace(m, sa, true)
}

func colleagueCompactMetaTextForWorkspace(m locales.Messages, sa client.ActivityItem, isGit bool) string {
	parts := colleagueMetaPartsForWorkspace(m, sa, isGit)
	if len(parts) == 0 {
		return ""
	}
	joined := strings.Join(parts, " · ")
	if colleagueIsRoleManaged(sa.Collab) && len(parts) >= 3 && utf8.RuneCountInString(joined) > 32 {
		return strings.Join(parts[:2], " · ")
	}
	return joined
}

func colleagueConfigTooltip(m locales.Messages, sa client.ActivityItem) string {
	return colleagueConfigTooltipForWorkspace(m, sa, true)
}

func colleagueConfigTooltipForWorkspace(m locales.Messages, sa client.ActivityItem, isGit bool) string {
	c := sa.Collab
	if c == nil {
		return ""
	}
	var parts []string
	if hk := colleagueHarnessKind(sa); hk != "" {
		_, label := harnessMarkAndShortName(hk)
		parts = append(parts, label)
	}
	if md := colleagueEffectiveModel(sa); md != "" {
		parts = append(parts, md)
	}
	if ef := strings.TrimSpace(c.Effort); ef != "" {
		parts = append(parts, ef)
	}
	if role := strings.TrimSpace(c.Role); role != "" {
		parts = append(parts, role)
	}
	if len(parts) > 0 {
		return strings.Join(parts, " · ")
	}
	return strings.Join(colleagueMetaPartsForWorkspace(m, sa, isGit), " · ")
}

func formatSubagentCostUSD(met *client.SubagentTelemetry) (text string, isEstimated bool) {
	if met == nil || math.IsNaN(met.CostUSD) || math.IsInf(met.CostUSD, 0) {
		return "", false
	}
	src := strings.ToLower(strings.TrimSpace(met.CostSource))
	hasTokens := met.TotalTokens > 0 || met.InputTokens > 0 || met.OutputTokens > 0
	hasKnownZero := src != "" && src != protocol.UsageCostSourceUnknown && hasTokens
	if met.CostUSD <= 0 && !hasKnownZero {
		return "", false
	}
	formatted := client.FormatCostUSD(met.CostUSD, src)
	if formatted == "" || formatted == "—" {
		return "", false
	}
	if src == protocol.UsageCostSourceEstimated {
		return "~" + formatted, true
	}
	return formatted, false
}

func formatSubagentTokenBreakdown(msgs locales.Messages, met *client.SubagentTelemetry, locale string) (totalText, detailText string) {
	if met == nil {
		return "", ""
	}
	total := met.TotalTokens
	if total <= 0 {
		total = met.InputTokens + met.OutputTokens
	}
	if total <= 0 {
		return "", ""
	}
	totalText = client.FormatTurnTokenTotal(total, locale, false)
	parts := make([]string, 0, 5)
	if met.InputTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailInput(client.FormatCompactTokensForLocale(met.InputTokens, locale)))
	}
	if met.OutputTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailOutput(client.FormatCompactTokensForLocale(met.OutputTokens, locale)))
	}
	if met.CachedTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailCached(client.FormatCompactTokensForLocale(met.CachedTokens, locale)))
	}
	if met.ReasoningTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailReasoning(client.FormatCompactTokensForLocale(met.ReasoningTokens, locale)))
	}
	if met.CacheWriteTokens > 0 {
		parts = append(parts, msgs.TimelineTurnMetricsDetailCacheWrite(client.FormatCompactTokensForLocale(met.CacheWriteTokens, locale)))
	}
	return totalText, strings.Join(parts, " · ")
}

func subagentTelemetryHasDisplayData(met *client.SubagentTelemetry) bool {
	if met == nil {
		return false
	}
	if costText, _ := formatSubagentCostUSD(met); costText != "" {
		return true
	}
	return met.TokensPerSec > 0 ||
		met.TotalTokens > 0 ||
		met.InputTokens > 0 ||
		met.OutputTokens > 0 ||
		met.DurationMs > 0 ||
		met.TTFTMs > 0
}

func colleagueShouldShowTelemetryStrip(sa client.ActivityItem) bool {
	c := sa.Collab
	if c == nil {
		return false
	}
	if colleagueHarnessKind(sa) != "" ||
		strings.TrimSpace(c.Role) != "" ||
		colleagueEffectiveModel(sa) != "" ||
		strings.TrimSpace(c.Effort) != "" {
		return true
	}
	return subagentTelemetryHasDisplayData(c.Metrics)
}

func colleaguePhasePresentation(m locales.Messages, spec ThemeSpec, sa client.ActivityItem, turnActive, bgWaiting bool) (label string, col s.Color) {
	phase := resolveSubagentPhase(sa)
	live := isSubagentLive(sa, turnActive)
	switch {
	case phase == "pending":
		return m.CollabPhasePending(), spec.Tokens.StatusApproval
	case phase == "failed":
		return m.CollabPhaseFailed(), spec.Tokens.StatusFailed
	case live:
		return m.CollabPhaseWorking(), spec.Tokens.StatusWorking
	case phase == "dispatched" && bgWaiting:
		bgCol := spec.Tokens.StatusBackground
		if bgCol.A == 0 {
			bgCol = spec.Tokens.StatusWorking
		}
		if bgCol.A == 0 && spec.UI != nil {
			bgCol = spec.UI.Accent
		}
		return m.CollabPhaseBackground(), bgCol
	case phase == "dispatched":
		if spec.UI != nil && spec.UI.TextMuted.IsSet() {
			return m.CollabPhaseDispatched(), spec.UI.TextMuted
		}
		return m.CollabPhaseDispatched(), spec.Tokens.StatusMuted
	default: // "reported"
		return m.CollabPhaseReported(), spec.Tokens.StatusDone
	}
}

func truncateColleagueSummary(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || maxRunes <= 0 || utf8.RuneCountInString(trimmed) <= maxRunes {
		return trimmed
	}
	runes := []rune(trimmed)
	if maxRunes <= 1 {
		return string(runes[:1])
	}
	return strings.TrimRight(string(runes[:maxRunes-1]), " \t\r\n") + "…"
}

func formatCollabByteSize(n int) string {
	if n <= 0 {
		return "0 B"
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024.0*1024.0))
}

func formatCollabTimestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("15:04")
}

func splitCollabBriefSections(c *client.SubagentCollab) (inlineSecs, ruleSecs []client.CollabBriefSection) {
	if c == nil || len(c.BriefSections) == 0 {
		return nil, nil
	}
	for _, sec := range c.BriefSections {
		if strings.TrimSpace(sec.Body) == "" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(sec.Kind), "rules") {
			ruleSecs = append(ruleSecs, sec)
		} else {
			inlineSecs = append(inlineSecs, sec)
		}
	}
	return inlineSecs, ruleSecs
}

func collabSectionHeadingLabel(m locales.Messages, sec client.CollabBriefSection) string {
	switch strings.ToLower(strings.TrimSpace(sec.Kind)) {
	case "context":
		return m.CollabSectionContext()
	case "deliverable":
		return m.CollabSectionDeliverable()
	case "task":
		h := strings.TrimSpace(sec.Heading)
		switch strings.ToLower(h) {
		case "", "task", "goal", "objective", "任务", "目标", "需求":
			return ""
		default:
			return h
		}
	default:
		return strings.TrimSpace(sec.Heading)
	}
}

func formatColleagueTranscriptCopyText(m locales.Messages, sa client.ActivityItem, displayName string, turnActive, bgWaiting bool) string {
	c := sa.Collab
	var blocks []string

	leadHeader := m.CollabLeadName() + " " + m.CollabVerbAssigned(displayName)
	var assignParts []string
	if c != nil {
		inlineSecs, ruleSecs := splitCollabBriefSections(c)
		if len(inlineSecs) > 0 {
			for _, sec := range inlineSecs {
				if lbl := collabSectionHeadingLabel(m, sec); lbl != "" {
					assignParts = append(assignParts, lbl+":\n"+strings.TrimSpace(sec.Body))
				} else {
					assignParts = append(assignParts, strings.TrimSpace(sec.Body))
				}
			}
		} else if brief := strings.TrimSpace(c.Brief); brief != "" {
			assignParts = append(assignParts, brief)
		}
		if len(ruleSecs) > 0 {
			var ruleBodies []string
			for _, rs := range ruleSecs {
				if h := strings.TrimSpace(rs.Heading); h != "" {
					ruleBodies = append(ruleBodies, h+"\n"+strings.TrimSpace(rs.Body))
				} else {
					ruleBodies = append(ruleBodies, strings.TrimSpace(rs.Body))
				}
			}
			assignParts = append(assignParts, m.CollabRulesFold(len(ruleSecs))+":\n"+strings.Join(ruleBodies, "\n\n"))
		}
	}
	if len(assignParts) == 0 {
		if sum := colleagueSummary(sa, displayName); sum != "" {
			assignParts = append(assignParts, sum)
		}
	}
	if len(assignParts) > 0 {
		blocks = append(blocks, leadHeader+":\n"+strings.Join(assignParts, "\n\n"))
	} else {
		blocks = append(blocks, leadHeader)
	}

	if c != nil {
		for _, fu := range c.FollowUps {
			if txt := strings.TrimSpace(fu.Text); txt != "" {
				blocks = append(blocks, m.CollabLeadName()+" "+m.CollabVerbFollowup()+":\n"+txt)
			}
		}
	}

	phase := resolveSubagentPhase(sa)
	live := isSubagentLive(sa, turnActive)
	var replyHeader string
	var replyParts []string
	switch {
	case phase == "pending":
		replyHeader = displayName + " " + m.CollabPhasePending()
	case live:
		replyHeader = displayName + " " + m.CollabVerbWorking()
		replyParts = append(replyParts, m.CollabWorkingPresence())
	case phase == "dispatched" && bgWaiting:
		replyHeader = displayName + " " + m.CollabPhaseBackground()
		replyParts = append(replyParts, m.CollabBackgroundPresence())
	case phase == "dispatched":
		replyHeader = displayName + " " + m.CollabVerbDispatched()
		replyParts = append(replyParts, m.CollabDispatchedPresence())
	case phase == "failed":
		replyHeader = displayName + " " + m.CollabVerbBlocked()
		if c != nil && strings.TrimSpace(c.Handoff) != "" {
			replyParts = append(replyParts, strings.TrimSpace(c.Handoff))
		} else if out := strings.TrimSpace(sa.Output); out != "" {
			replyParts = append(replyParts, out)
		}
	default:
		replyHeader = displayName + " " + m.CollabVerbHandoff()
		if c != nil && strings.TrimSpace(c.Handoff) != "" {
			replyParts = append(replyParts, strings.TrimSpace(c.Handoff))
		} else if out := strings.TrimSpace(sa.Output); out != "" {
			replyParts = append(replyParts, out)
		}
	}
	if c != nil && len(c.Updates) > 0 {
		var updLines []string
		for _, u := range c.Updates {
			if t := strings.TrimSpace(u.Text); t != "" {
				updLines = append(updLines, "· "+t)
			}
		}
		if len(updLines) > 0 {
			replyParts = append(replyParts, strings.Join(updLines, "\n"))
		}
	}
	if len(replyParts) > 0 {
		blocks = append(blocks, replyHeader+":\n"+strings.Join(replyParts, "\n"))
	} else {
		blocks = append(blocks, replyHeader)
	}

	return strings.Join(blocks, "\n\n")
}

// -----------------------------------------------------------------------------
// Selvedge & Shuttle Vector Painters for Colleague Cards & Collaboration Ledger
// -----------------------------------------------------------------------------

func colleagueCirclePath(cx, cy, rad float32) *ui.Path {
	k := float32(0.55228475) * rad
	var p ui.Path
	p.MoveTo(cx, cy-rad).
		CubeTo(cx+k, cy-rad, cx+rad, cy-k, cx+rad, cy).
		CubeTo(cx+rad, cy+k, cx+k, cy+rad, cx, cy+rad).
		CubeTo(cx-k, cy+rad, cx-rad, cy+k, cx-rad, cy).
		CubeTo(cx-rad, cy-k, cx-k, cy-rad, cx, cy-rad).
		Close()
	return &p
}

// drawColleagueAvatarRing paints the 28×28 colleague monogram medallion disc and
// outer semantic presence ring (orbiting live arc, slow calm background arc,
// static dashed handoff ring, solid reported ring with done indicator, dotted
// pending ring, or failed ring).
func drawColleagueAvatarRing(
	p *ui.Painter,
	r ui.Rect,
	tone, statusCol, cardBg s.Color,
	phase string,
	isLive, bgWaiting, animate, reduceMotion, slow bool,
) {
	drawColleagueAvatarRingWithSettle(p, r, tone, statusCol, cardBg, phase, isLive, bgWaiting, animate, reduceMotion, slow, 1.0)
}

func drawColleagueAvatarRingWithSettle(
	p *ui.Painter,
	r ui.Rect,
	tone, statusCol, cardBg s.Color,
	phase string,
	isLive, bgWaiting, animate, reduceMotion, slow bool,
	settleProgress float32,
) {
	if r.W <= 6 || r.H <= 6 {
		return
	}
	settleProgress = clamp01f(settleProgress)
	tone = resolvePainterColor(p, tone)
	statusCol = resolvePainterColor(p, statusCol)
	cardBg = resolvePainterColor(p, cardBg)

	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	dim := min(r.W, r.H)
	innerRad := min(float32(10.0), dim*0.36)
	ringRad := dim*0.5 - 1.5

	// 1. Inner tinted monogram disc (20×20 at 28×28).
	p.Fill(ui.Rect{
		X: cx - innerRad,
		Y: cy - innerRad,
		W: innerRad * 2,
		H: innerRad * 2,
	}, tone.Alpha(0.14), innerRad)

	if ringRad <= innerRad+0.5 {
		return
	}
	ringRect := ui.Rect{
		X: cx - ringRad,
		Y: cy - ringRad,
		W: ringRad * 2,
		H: ringRad * 2,
	}

	// 2. Outer semantic presence ring.
	switch {
	case phase == "pending":
		path := colleagueCirclePath(cx, cy, ringRad)
		path.Dash(0, 1.8, 2.6)
		p.StrokePath(path, 1.35, statusCol.Alpha(0.82))

	case isLive:
		p.Border(ringRect, tone.Alpha(0.20), 1.3, ringRad)
		ang := activityLoaderFramePhase(p, colleagueRingPeriodSec, colleagueRingStaticPhase, animate, reduceMotion, slow)
		const (
			arcSpan = 110.0 * math.Pi / 180.0
			segs    = 14
		)
		var arc [segs][2]float32
		for i := 0; i < segs; i++ {
			a := ang + arcSpan*float64(i)/float64(segs-1)
			arc[i] = [2]float32{
				cx + ringRad*float32(math.Cos(a)),
				cy + ringRad*float32(math.Sin(a)),
			}
		}
		arcCol := tone.Alpha(0.92)
		strokeW := float32(1.65)
		p.StrokePolyline(arc[:], strokeW, arcCol)
		for _, end := range [2][2]float32{arc[0], arc[segs-1]} {
			p.Fill(ui.Rect{X: end[0] - strokeW*0.5, Y: end[1] - strokeW*0.5, W: strokeW, H: strokeW}, arcCol, strokeW*0.5)
		}

	case phase == "dispatched" && bgWaiting:
		// Calm background ring: slower 2.9s orbiting arc with softer opacity (~0.60),
		// distinct from active 1.45s working ring and static dashed handoff ring.
		ringCol := tone
		if ringCol.A == 0 {
			ringCol = statusCol
		}
		p.Border(ringRect, ringCol.Alpha(0.16), 1.2, ringRad)
		ang := activityLoaderFramePhase(p, colleagueBgRingPeriodSec, colleagueRingStaticPhase, animate, reduceMotion, slow)
		const (
			arcSpan = 88.0 * math.Pi / 180.0
			segs    = 12
		)
		var arc [segs][2]float32
		for i := 0; i < segs; i++ {
			a := ang + arcSpan*float64(i)/float64(segs-1)
			arc[i] = [2]float32{
				cx + ringRad*float32(math.Cos(a)),
				cy + ringRad*float32(math.Sin(a)),
			}
		}
		arcCol := ringCol.Alpha(0.60)
		strokeW := float32(1.45)
		p.StrokePolyline(arc[:], strokeW, arcCol)
		for _, end := range [2][2]float32{arc[0], arc[segs-1]} {
			p.Fill(ui.Rect{X: end[0] - strokeW*0.5, Y: end[1] - strokeW*0.5, W: strokeW, H: strokeW}, arcCol, strokeW*0.5)
		}

	case phase == "dispatched":
		path := colleagueCirclePath(cx, cy, ringRad)
		path.Dash(0, 3.0, 2.5)
		p.StrokePath(path, 1.25, tone.Alpha(0.65))

	case phase == "failed":
		p.Border(ringRect, statusCol.Alpha(0.85), 1.4, ringRad)

	case phase == "reported":
		ringAlpha := float32(0.72)
		if settleProgress < 1 {
			ringAlpha = 0.28 + 0.44*settleProgress
		}
		p.Border(ringRect, tone.Alpha(ringAlpha), 1.25, ringRad)
		if settleProgress < 1 {
			// Restrained Selvedge shuttle sweep from top (-90°) to completion dot (+45°).
			const (
				startAng = -math.Pi / 2.0
				endAng   = math.Pi / 4.0
				segs     = 10
			)
			curEnd := startAng + (endAng-startAng)*float64(settleProgress)
			var sweep [segs][2]float32
			for i := 0; i < segs; i++ {
				a := startAng + (curEnd-startAng)*float64(i)/float64(segs-1)
				sweep[i] = [2]float32{
					cx + ringRad*float32(math.Cos(a)),
					cy + ringRad*float32(math.Sin(a)),
				}
			}
			p.StrokePolyline(sweep[:], 1.5, statusCol.Alpha(0.88))
			tip := sweep[segs-1]
			p.Fill(ui.Rect{X: tip[0] - 1.5, Y: tip[1] - 1.5, W: 3.0, H: 3.0}, statusCol, 1.5)
		}
		// Subtle bottom-right completion badge with card-background halo cutout.
		bx := cx + ringRad*0.70
		by := cy + ringRad*0.70
		dotScale := float32(0.35 + 0.65*settleProgress)
		haloD := float32(7.5) * dotScale
		dotD := float32(5.2) * dotScale
		if cardBg.A > 0 {
			p.Fill(ui.Rect{X: bx - haloD*0.5, Y: by - haloD*0.5, W: haloD, H: haloD}, cardBg, haloD*0.5)
		}
		p.Fill(ui.Rect{X: bx - dotD*0.5, Y: by - dotD*0.5, W: dotD, H: dotD}, statusCol.Alpha(0.95), dotD*0.5)

	default:
		p.Border(ringRect, tone.Alpha(0.40), 1.15, ringRad)
	}
}

// drawColleaguePointerNotch paints a crisp geometric upward caret linking an
// open below-row Collaboration Ledger drawer directly to its selected colleague card.
func drawColleaguePointerNotch(p *ui.Painter, r ui.Rect, alignFraction float32, fillCol, borderCol s.Color) {
	if r.W < 16 || r.H < 3 {
		return
	}
	fillCol = resolvePainterColor(p, fillCol)
	borderCol = resolvePainterColor(p, borderCol)

	if alignFraction < 0.08 {
		alignFraction = 0.08
	}
	if alignFraction > 0.92 {
		alignFraction = 0.92
	}
	halfW := float32(5.5)
	cx := r.X + r.W*alignFraction
	minX := r.X + halfW + 10
	maxX := r.X + r.W - halfW - 10
	if maxX > minX {
		cx = clampFloat32(cx, minX, maxX)
	}
	topY := r.Y + 0.75
	botY := r.Y + r.H

	var tri ui.Path
	tri.MoveTo(cx-halfW, botY).LineTo(cx, topY).LineTo(cx+halfW, botY).Close()
	p.FillPath(&tri, fillCol)

	var edges ui.Path
	edges.MoveTo(cx-halfW, botY).LineTo(cx, topY).LineTo(cx+halfW, botY)
	p.StrokePath(&edges, 1.15, borderCol)
}

// drawColleagueHandoffBridge paints the Selvedge shuttle bridge between the Lead
// monogram and the Colleague monogram inside the Collaboration Ledger header.
func drawColleagueHandoffBridge(p *ui.Painter, r ui.Rect, leadCol, colleagueCol s.Color) {
	drawColleagueHandoffBridgeProgress(p, r, leadCol, colleagueCol, 1.0)
}

func drawColleagueHandoffBridgeProgress(p *ui.Painter, r ui.Rect, leadCol, colleagueCol s.Color, progress float32) {
	if r.W < 14 || r.H < 6 {
		return
	}
	progress = clamp01f(progress)
	leadCol = resolvePainterColor(p, leadCol)
	colleagueCol = resolvePainterColor(p, colleagueCol)

	y := r.Y + r.H*0.5
	x0 := r.X + 1.0
	x1 := r.X + r.W - 2.0

	linePull := min(float32(1), progress*1.30)
	lineEnd := x0 + (x1-2.5-x0)*linePull
	if lineEnd > x0 {
		var stitch ui.Path
		stitch.MoveTo(x0, y).LineTo(lineEnd, y).Dash(0, 3.0, 2.5)
		p.StrokePath(&stitch, 1.1, leadCol.MixOklab(colleagueCol, 0.5).Alpha(0.60))
	}

	midStart := x0 + 4.0
	midRest := r.X + r.W*0.44
	midX := midStart + (midRest-midStart)*progress
	halfLen := float32(3.0) + float32(1.0)*progress
	var shuttle ui.Path
	shuttle.MoveTo(midX-halfLen, y).QuadTo(midX, y-2.5, midX+halfLen, y).QuadTo(midX, y+2.5, midX-halfLen, y).Close()
	p.FillPath(&shuttle, colleagueCol.Alpha(0.55+0.20*progress))

	var arrow ui.Path
	arrow.MoveTo(x1-4.0, y-2.8).LineTo(x1, y).LineTo(x1-4.0, y+2.8)
	p.StrokePath(&arrow, 1.15, colleagueCol.Alpha(0.42+0.46*progress))
}

// drawColleagueLedgerStitch paints the Selvedge running-stitch connector rail
// vertically down the left 20px avatar column between consecutive ledger entries.
func drawColleagueLedgerStitch(p *ui.Painter, r ui.Rect, col s.Color) {
	if r.W < 8 || r.H <= 26 {
		return
	}
	col = resolvePainterColor(p, col)
	cx := r.X + r.W*0.5
	y0 := r.Y + 23.0
	y1 := r.Y + r.H - 1.0
	if y1 <= y0+2 {
		return
	}
	var st ui.Path
	st.MoveTo(cx, y0).LineTo(cx, y1).Dash(0, 2.5, 2.5)
	p.StrokePath(&st, 1.15, col)
}

// -----------------------------------------------------------------------------
// Compact Editorial Markdown Options for Collaboration Ledger Prose
// -----------------------------------------------------------------------------

func (app *App) collabMarkdownOpts(spec ThemeSpec, muted bool, withRichBlocks bool) *markdown.Options {
	if app.mdOpts.Theme == nil || app.mdPreviewOpts.Theme == nil {
		app.configureMarkdownOptions()
	}

	t := spec.UI
	if t == nil {
		t = ui.Current().Theme()
	}
	theme := &markdown.Theme{}
	if muted {
		syncThoughtMarkdownTheme(theme, t, spec)
		theme.FontSize = chatDetailFontSize + 0.5
		theme.LineHeight = 1.52
	} else {
		syncChatMarkdownTheme(theme, t, spec)
		theme.FontSize = chatRowFontSize + 0.5
		theme.LineHeight = 1.54
	}
	theme.BlockSpacing = 0.48
	theme.ItemSpacing = 0.22
	theme.ListIndent = 1.30
	theme.CodeBlockRadius = RadiusMD
	theme.CodeBlockPadding = 0.65
	headingColor := t.Text
	if muted {
		headingColor = t.TextMuted
	}
	theme.Headings = [6]markdown.HeadingStyle{
		{Size: 1.12, Weight: s.Semibold, Color: headingColor, Top: 0.72, Bottom: 0.26, Rule: false},
		{Size: 1.07, Weight: s.Semibold, Color: headingColor, Top: 0.64, Bottom: 0.24, Rule: false},
		{Size: 1.03, Weight: s.Semibold, Color: headingColor, Top: 0.56, Bottom: 0.22, Rule: false},
		{Size: 1.00, Weight: s.Semibold, Color: headingColor, Top: 0.48, Bottom: 0.20, Rule: false},
		{Size: 1.00, Weight: s.Semibold, Color: headingColor, Top: 0.44, Bottom: 0.18, Rule: false},
		{Size: 1.00, Weight: s.Semibold, Color: t.TextMuted, Top: 0.44, Bottom: 0.18, Rule: false},
	}
	return app.cloneMarkdownOptsForContainer(theme, withRichBlocks, 560)
}

func (app *App) renderCollabProse(spec ThemeSpec, text string, muted bool) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return
	}
	meta := app.cachedMarkdownMeta(clean, false)
	opts := app.collabMarkdownOpts(spec, muted, meta.hasRichBlocks)
	markdown.View(preprocessMarkdownForDisplay(clean), opts)
	if len(meta.galleryImages) > 0 {
		key := fmt.Sprintf("collab-img-%x", hashMarkdownTextKey(clean).hash)
		app.renderInlineImageGalleryRefs(key, meta.galleryImages)
	}
}

// -----------------------------------------------------------------------------
// Folded Subagent Section: Colleague Cards (2-Column Pairs / Wide) + Ledger
// -----------------------------------------------------------------------------

type colleagueRowChunk struct {
	rowIdx  int
	startAt int
	items   []client.ActivityItem
	wide    bool
}

func resolveMessageSubagentByID(msg *timelineMessage, itemID string) (client.ActivityItem, int, []client.ActivityItem, bool) {
	sum := resolveMessageActivity(msg)
	subs := sum.SubagentItems()
	for i, sa := range subs {
		if sa.ID == itemID {
			return sa, i, subs, true
		}
	}
	return client.ActivityItem{}, -1, subs, false
}

func (app *App) renderFoldedSubagentSection(msg *timelineMessage, foldKey string) {
	c := ui.Current()
	moreKey := foldKey + "|subagents-more"

	ui.Show(func() bool {
		app.timelineRev.Get()
		if app.isToolsExpanded(msg) {
			return false
		}
		return resolveMessageActivity(msg).SubagentCount > 0
	}, func() {
		ui.Column().Key(fmt.Sprintf("subagent-section-%d", msg.ID)).
			Style(s.Width(s.Fill), s.Gap(SpaceTight)).
			Children(func() {
				// Quiet colleague count caption ("2 位协作者" / "2 colleagues").
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(SpaceHair, SpaceHair, 0, SpaceHair)).Children(func() {
					ui.Text(func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						n := len(resolveMessageActivity(msg).SubagentItems())
						if n == 0 {
							return ""
						}
						return app.msgs().CollabSectionCount(n)
					}).Style(
						s.Font(platformChatFont()),
						s.FontSize(chatBadgeFontSize),
						s.FontWeight(s.Medium),
						s.FontFeatures("tnum"),
						s.SingleLine(true),
						s.TextColor(s.Palette.TextMuted),
					)
				})

				// Responsive rows of Colleague Cards (2-column pairs on standard widths,
				// single wide card for 1 item / odd trailing item / narrow <460px center pane).
				ui.For(func() []colleagueRowChunk {
					app.timelineRev.Get()
					app.shellRev.Get()
					if app.isToolsExpanded(msg) {
						return nil
					}
					subs := resolveMessageActivity(msg).SubagentItems()
					if len(subs) == 0 {
						return nil
					}
					visible := subs
					if len(subs) > colleagueVisibleLimit && !app.isActivityItemExpanded(moreKey) {
						visible = subs[:colleagueVisibleLimit]
					}
					centerW := app.estimatedCenterWidth(c.Size().Get().Width)
					stackWide := centerW > 0 && centerW < colleaguePairMinCenterWidth
					if stackWide {
						chunks := make([]colleagueRowChunk, len(visible))
						for i, sa := range visible {
							chunks[i] = colleagueRowChunk{
								rowIdx:  i,
								startAt: i,
								items:   []client.ActivityItem{sa},
								wide:    true,
							}
						}
						return chunks
					}
					chunks := make([]colleagueRowChunk, 0, (len(visible)+1)/2)
					for i := 0; i < len(visible); i += 2 {
						end := min(i+2, len(visible))
						slice := visible[i:end]
						chunks = append(chunks, colleagueRowChunk{
							rowIdx:  len(chunks),
							startAt: i,
							items:   slice,
							wide:    len(slice) == 1,
						})
					}
					return chunks
				}, func(row colleagueRowChunk) string {
					ids := make([]string, len(row.items))
					for i, it := range row.items {
						ids[i] = it.ID
					}
					mode := "pair"
					if row.wide {
						mode = "wide"
					}
					return fmt.Sprintf("sub-row-%d:%s:%s", msg.ID, mode, strings.Join(ids, "+"))
				}, func(row colleagueRowChunk) {
					rowItemIDs := make([]string, len(row.items))
					for i, it := range row.items {
						rowItemIDs[i] = it.ID
					}

					ui.Column().Style(s.Width(s.Fill), s.Gap(Space1)).Children(func() {
						if row.wide {
							app.renderColleagueCard(msg, foldKey, rowItemIDs[0], rowItemIDs, row.startAt, true)
						} else {
							ui.Row().Style(s.Width(s.Fill), s.Gap(Space2), s.Align(s.Stretch)).Children(func() {
								for slot, id := range rowItemIDs {
									app.renderColleagueCard(msg, foldKey, id, rowItemIDs, row.startAt+slot, false)
								}
							})
						}

						// Full-width Collaboration Ledger drawer below the row (mutually exclusive per row).
						type openRowDrawerKey struct {
							selectedID string
							slot       int
							rowLen     int
							turnActive bool
							phase      string
							live       bool
							bgWaiting  bool
							dataSig    string
							themeRev   uint64
						}
						ui.DynamicOn(func() openRowDrawerKey {
							app.timelineRev.Get()
							tRev := app.themeRev.Get()
							turnActive := msg != nil && !msg.Done
							for slot, id := range rowItemIDs {
								dk := activityDetailKey(foldKey, id)
								if !app.isActivityItemExpanded(dk) {
									continue
								}
								sa, _, _, ok := resolveMessageSubagentByID(msg, id)
								if !ok || !activityItemHasDetails(sa) {
									continue
								}
								live := isSubagentLive(sa, turnActive)
								bgWaiting := !live && app.isSubagentBgWaiting(msg, sa)
								return openRowDrawerKey{
									selectedID: id,
									slot:       slot,
									rowLen:     len(rowItemIDs),
									turnActive: turnActive,
									phase:      resolveSubagentPhase(sa),
									live:       live,
									bgWaiting:  bgWaiting,
									dataSig:    colleagueLedgerDataSignature(sa),
									themeRev:   tRev,
								}
							}
							return openRowDrawerKey{themeRev: tRev}
						}, func(k openRowDrawerKey) {
							if k.selectedID == "" {
								return
							}
							sa, absIdx, allSubs, ok := resolveMessageSubagentByID(msg, k.selectedID)
							if !ok {
								return
							}
							align := float32(0.50)
							if k.rowLen == 2 {
								if k.slot == 0 {
									align = 0.25
								} else {
									align = 0.75
								}
							}
							app.renderColleagueLedgerDrawer(msg, foldKey, absIdx, sa, colleagueTypeCounts(allSubs), align)
						})
					})
				})

				// Quiet disclosure row for >4 colleagues so large fan-outs stay calm and fast.
				ui.Show(func() bool {
					app.timelineRev.Get()
					return len(resolveMessageActivity(msg).SubagentItems()) > colleagueVisibleLimit
				}, func() {
					moreExpandedFn := func() bool {
						app.timelineRev.Get()
						return app.isActivityItemExpanded(moreKey)
					}
					moreLabelFn := func() string {
						app.timelineRev.Get()
						app.themeRev.Get()
						m := app.msgs()
						if app.isActivityItemExpanded(moreKey) {
							return "▾ " + m.CollabLess()
						}
						extra := len(resolveMessageActivity(msg).SubagentItems()) - colleagueVisibleLimit
						if extra < 1 {
							return ""
						}
						return "▸ " + m.CollabMore(extra)
					}
					btn := ui.ButtonBase().Key(fmt.Sprintf("subagent-more-%d", msg.ID)).
						Role(ui.RoleButton).
						Expanded(moreExpandedFn).
						Label(moreLabelFn).
						KeepFocus().
						TabStop(false).
						Style(
							s.Width(s.Fill),
							s.Padding(Space1+1, SpaceSnug),
							s.Radius(RadiusMD),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Dynamic(func() s.Attr {
								app.themeRev.Get()
								spec := app.currentTheme()
								return s.Of(
									s.Background(spec.Tokens.TrayBg),
									s.BorderWidth(1),
									s.BorderColor(spec.Tokens.HairlineBorder),
									s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.42))),
									s.Pressed(s.Background(spec.Tokens.MenuSelectedBg), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.55))),
								)
							}),
						)
					btn.OnClick(func() {
						if app.activityItemExpanded == nil {
							app.activityItemExpanded = make(map[string]bool)
						}
						app.activityItemExpanded[moreKey] = !app.activityItemExpanded[moreKey]
						app.notifyTimeline()
					})
					btn.Children(func() {
						ui.Text(moreLabelFn).Style(
							s.Font(platformChatFont()),
							s.FontSize(chatDetailFontSize),
							s.FontWeight(s.Medium),
							s.SingleLine(true),
							s.TextColor(s.Palette.TextMuted),
						)
					})
				})
			})
	})
}

func colleagueLedgerDataSignature(sa client.ActivityItem) string {
	h := fnv.New64a()
	writeStr := func(v string) {
		_, _ = h.Write([]byte(v))
		_, _ = h.Write([]byte{0})
	}
	writeStr(sa.ID)
	writeStr(sa.Name)
	writeStr(sa.Title)
	writeStr(sa.Status)
	writeStr(sa.InputText)
	writeStr(sa.Output)
	writeStr(sa.Summary)
	writeStr(fmt.Sprintf("%d|%d", sa.DurationMs, sa.UpdatedAt.UnixNano()))
	for _, loc := range sa.Locations {
		writeStr(fmt.Sprintf("%s:%d-%d", loc.Path, loc.StartLine, loc.EndLine))
	}
	for _, fp := range sa.FilePaths {
		writeStr(fp)
	}
	c := sa.Collab
	if c == nil {
		return fmt.Sprintf("raw:%016x", h.Sum64())
	}
	writeStr(c.DisplayName)
	writeStr(c.Phase)
	writeStr(string(c.Harness))
	writeStr(c.Role)
	writeStr(c.ModelDisplay)
	writeStr(c.ModelRaw)
	writeStr(c.Effort)
	writeStr(c.ChildSessionID)
	writeStr(c.ConversationID)
	writeStr(c.Summary)
	writeStr(c.Brief)
	writeStr(c.Handoff)
	writeStr(fmt.Sprintf("%t|%d", c.BriefTruncated, c.BriefOriginalBytes))
	for _, bs := range c.BriefSections {
		writeStr(bs.Kind)
		writeStr(bs.Heading)
		writeStr(bs.Body)
	}
	for _, st := range c.SubTasks {
		writeStr(st.Name)
		writeStr(st.Agent)
		writeStr(st.Task)
	}
	for _, fu := range c.FollowUps {
		writeStr(fu.ItemID)
		writeStr(fu.Text)
		writeStr(fmt.Sprintf("%d", fu.At.UnixNano()))
	}
	for _, upd := range c.Updates {
		writeStr(upd.Text)
		writeStr(fmt.Sprintf("%d", upd.At.UnixNano()))
	}
	if m := c.Metrics; m != nil {
		writeStr(fmt.Sprintf(
			"%.6f|%s|%.1f|%s|%d|%d|%d|%d|%d|%d|%d|%d",
			m.CostUSD,
			m.CostSource,
			m.TokensPerSec,
			m.ThroughputTier,
			m.TotalTokens,
			m.InputTokens,
			m.OutputTokens,
			m.ReasoningTokens,
			m.CachedTokens,
			m.CacheWriteTokens,
			m.DurationMs,
			m.TTFTMs,
		))
	}
	return fmt.Sprintf("c:%016x", h.Sum64())
}

// -----------------------------------------------------------------------------
// Colleague Card (Compact 2-Column & Wide 1-Column Variants)
// -----------------------------------------------------------------------------

func (app *App) renderColleagueAvatarBox(
	key string,
	msg *timelineMessage,
	itemID string,
	fallbackIdx int,
) {
	c := ui.Current()
	type avatarPaintState struct {
		monogram     string
		tone         s.Color
		statusCol    s.Color
		cardBg       s.Color
		phase        string
		isLive       bool
		bgWaiting    bool
		animate      bool
		reduceMotion bool
		startedAt    time.Time
		fontSize     float32
	}

	resolveState := func() avatarPaintState {
		spec := app.currentTheme()
		tok := app.surfaceTokens()
		sa, absIdx, allSubs, ok := resolveMessageSubagentByID(msg, itemID)
		if !ok {
			return avatarPaintState{}
		}
		idx := absIdx
		if idx < 0 {
			idx = fallbackIdx
		}
		turnActive := msg != nil && !msg.Done
		dn := colleagueDisplayName(app.msgs(), sa, idx, colleagueTypeCounts(allSubs))
		monogram := colleagueMonogram(sa, dn, idx)
		toneIdx := colleagueToneIndex(sa, idx)
		tone := colleagueToneColor(spec, toneIdx)
		phase := resolveSubagentPhase(sa)
		live := isSubagentLive(sa, turnActive)
		bgWaiting := !live && app.isSubagentBgWaiting(msg, sa)
		var statusCol s.Color
		switch phase {
		case "pending":
			statusCol = tok.StatusApproval
		case "failed":
			statusCol = tok.StatusFailed
		default:
			statusCol = tok.StatusDone
		}
		cardBg := tok.CardBg.MixOklab(tone, 0.045).SRGB().Alpha(1.0)
		fontSize := float32(10.5)
		if utf8.RuneCountInString(monogram) >= 2 {
			fontSize = 9.5
		}
		return avatarPaintState{
			monogram:     monogram,
			tone:         tone,
			statusCol:    statusCol,
			cardBg:       cardBg,
			phase:        phase,
			isLive:       live,
			bgWaiting:    bgWaiting,
			animate:      app.shouldAnimateThinkingIn(c),
			reduceMotion: c != nil && c.Preferences().ReduceMotion,
			startedAt:    sa.StartedAt,
			fontSize:     fontSize,
		}
	}

	var (
		paintSt        avatarPaintState
		settleProgress float32 = 1
	)

	avatarBox := ui.Box().Key(key).
		AccessHidden(true).
		Style(
			s.Width(28),
			s.Height(28),
			s.NoShrink(true),
			s.Align(s.Center),
			s.Justify(s.Center),
		)

	app.bindShuttleTransitionSweep(c, avatarBox, func() bool {
		app.timelineRev.Get()
		sa, _, _, ok := resolveMessageSubagentByID(msg, itemID)
		if !ok {
			return false
		}
		return isSubagentLive(sa, msg != nil && !msg.Done)
	}, &settleProgress)

	ui.Effect(func() {
		app.timelineRev.Get()
		app.themeRev.Get()
		next := resolveState()
		if next != paintSt {
			paintSt = next
			avatarBox.Repaint()
		}
	})

	avatarBox.
		Draw(func(p *ui.Painter, r ui.Rect) {
			if paintSt.monogram == "" {
				return
			}
			slow := !paintSt.startedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(paintSt.startedAt) > thinkingLoaderSlowAfter
			drawColleagueAvatarRingWithSettle(p, r, paintSt.tone, paintSt.statusCol, paintSt.cardBg, paintSt.phase, paintSt.isLive, paintSt.bgWaiting, paintSt.animate, paintSt.reduceMotion, slow, settleProgress)
		}).
		Children(func() {
			ui.Text(func() string {
				app.timelineRev.Get()
				app.themeRev.Get()
				return resolveState().monogram
			}).
				Style(
					s.Font(platformChatFont()),
					s.FontWeight(s.Semibold),
					s.SingleLine(true),
					s.Dynamic(func() s.Attr {
						app.timelineRev.Get()
						app.themeRev.Get()
						st := resolveState()
						fs := st.fontSize
						if fs <= 0 {
							fs = 10.5
						}
						col := st.tone
						if !col.IsSet() {
							col = s.Palette.TextMuted
						}
						return s.Of(s.FontSize(fs), s.TextColor(col))
					}),
				).
				Unselectable()
		})
}

func (app *App) renderSmallMonogramBadge(monogram string, tone s.Color) {
	fontSize := float32(10)
	if utf8.RuneCountInString(monogram) >= 2 {
		fontSize = 9
	}
	ui.Box().
		AccessHidden(true).
		Style(
			s.Width(20),
			s.Height(20),
			s.NoShrink(true),
			s.Radius(RadiusPill),
			s.Background(tone.Alpha(0.14)),
			s.BorderWidth(1),
			s.BorderColor(tone.Alpha(0.32)),
			s.Align(s.Center),
			s.Justify(s.Center),
		).
		Children(func() {
			ui.Text(monogram).
				Style(
					s.Font(platformChatFont()),
					s.FontSize(fontSize),
					s.FontWeight(s.Semibold),
					s.SingleLine(true),
					s.TextColor(tone),
				).
				Unselectable()
		})
}

func (app *App) renderColleagueCard(
	msg *timelineMessage,
	foldKey string,
	itemID string,
	siblingIDs []string,
	fallbackIdx int,
	wide bool,
) {
	detailKey := activityDetailKey(foldKey, itemID)

	resolve := func() (client.ActivityItem, int, []client.ActivityItem, bool) {
		return resolveMessageSubagentByID(msg, itemID)
	}
	hasDetailsFn := func() bool {
		sa, _, _, ok := resolve()
		return ok && activityItemHasDetails(sa)
	}
	expandedFn := func() bool {
		app.timelineRev.Get()
		return hasDetailsFn() && app.isActivityItemExpanded(detailKey)
	}
	displayNameFn := func() string {
		app.timelineRev.Get()
		app.themeRev.Get()
		sa, absIdx, allSubs, ok := resolve()
		if !ok {
			return ""
		}
		idx := absIdx
		if idx < 0 {
			idx = fallbackIdx
		}
		return colleagueDisplayName(app.msgs(), sa, idx, colleagueTypeCounts(allSubs))
	}
	phaseLabelFn := func() string {
		app.timelineRev.Get()
		app.themeRev.Get()
		sa, _, _, ok := resolve()
		if !ok {
			return ""
		}
		turnActive := msg != nil && !msg.Done
		bgWaiting := !isSubagentLive(sa, turnActive) && app.isSubagentBgWaiting(msg, sa)
		lbl, _ := colleaguePhasePresentation(app.msgs(), app.currentTheme(), sa, turnActive, bgWaiting)
		return lbl
	}
	phaseColorFn := func() s.Color {
		app.timelineRev.Get()
		app.themeRev.Get()
		sa, _, _, ok := resolve()
		if !ok {
			return s.Palette.TextMuted
		}
		turnActive := msg != nil && !msg.Done
		bgWaiting := !isSubagentLive(sa, turnActive) && app.isSubagentBgWaiting(msg, sa)
		_, col := colleaguePhasePresentation(app.msgs(), app.currentTheme(), sa, turnActive, bgWaiting)
		return col
	}
	summaryFn := func() string {
		app.timelineRev.Get()
		app.themeRev.Get()
		sa, absIdx, allSubs, ok := resolve()
		if !ok {
			return ""
		}
		idx := absIdx
		if idx < 0 {
			idx = fallbackIdx
		}
		dn := colleagueDisplayName(app.msgs(), sa, idx, colleagueTypeCounts(allSubs))
		limit := colleagueCompactMaxRunes
		if wide {
			limit = colleagueWideMaxRunes
		}
		return truncateColleagueSummary(colleagueSummary(sa, dn), limit)
	}
	type cardMetaKey struct {
		harness  protocol.HarnessKind
		text     string
		tooltip  string
		themeRev uint64
	}
	resolveCardMetaKey := func(compact bool) cardMetaKey {
		app.timelineRev.Get()
		app.shellRev.Get()
		tRev := app.themeRev.Get()
		sa, _, _, ok := resolve()
		if !ok {
			return cardMetaKey{themeRev: tRev}
		}
		m := app.msgs()
		isGit := app.activeProjectIsGit()
		var txt string
		if compact {
			txt = colleagueCompactMetaTextForWorkspace(m, sa, isGit)
		} else {
			if parts := colleagueMetaPartsForWorkspace(m, sa, isGit); len(parts) > 0 {
				txt = strings.Join(parts, " · ")
			}
		}
		return cardMetaKey{
			harness:  colleagueHarnessKind(sa),
			text:     txt,
			tooltip:  colleagueConfigTooltipForWorkspace(m, sa, isGit),
			themeRev: tRev,
		}
	}
	durFn := func() string {
		app.timelineRev.Get()
		sa, _, _, ok := resolve()
		if !ok {
			return ""
		}
		if app.isSubagentBgWaiting(msg, sa) {
			if bg, matched := threadBackgroundWaitingActivity(app.activeThread(), sa.ID); matched && bg.StartedAtMs > 0 {
				return formatThinkingElapsed(max(time.Duration(0), time.Since(time.UnixMilli(bg.StartedAtMs))))
			}
		}
		return formatActivityDuration(sa.DurationMs)
	}
	cardStyleAttr := s.Dynamic(func() s.Attr {
		app.timelineRev.Get()
		app.themeRev.Get()
		spec := app.currentTheme()
		sa, absIdx, _, ok := resolve()
		toneIdx := fallbackIdx % 4
		if ok {
			idx := absIdx
			if idx < 0 {
				idx = fallbackIdx
			}
			toneIdx = colleagueToneIndex(sa, idx)
		}
		tone := colleagueToneColor(spec, toneIdx)
		expanded := hasDetailsFn() && app.isActivityItemExpanded(detailKey)
		restBg := spec.Tokens.CardBg.MixOklab(tone, 0.045).SRGB().Alpha(1.0)
		hoverBg := spec.Tokens.CardBg.MixOklab(tone, 0.085).SRGB().Alpha(1.0)
		pressBg := spec.Tokens.CardBg.MixOklab(tone, 0.115).SRGB().Alpha(1.0)
		restBorder := tone.Alpha(0.28)
		if expanded {
			restBg = spec.Tokens.CardBg.MixOklab(tone, 0.095).SRGB().Alpha(1.0)
			restBorder = tone.Alpha(0.55)
		}
		base := s.Of(
			s.Background(restBg),
			s.BorderWidth(1),
			s.BorderColor(restBorder),
		)
		if !hasDetailsFn() {
			return base
		}
		return s.Of(
			base,
			s.Hover(s.Background(hoverBg), s.BorderWidth(1), s.BorderColor(tone.Alpha(0.48))),
			s.Pressed(s.Background(pressBg), s.BorderWidth(1), s.BorderColor(tone.Alpha(0.62))),
		)
	})
	onCardClick := func() {
		if !hasDetailsFn() {
			return
		}
		if app.activityItemExpanded == nil {
			app.activityItemExpanded = make(map[string]bool)
		}
		wasOpen := app.activityItemExpanded[detailKey]
		// Row-level mutual exclusion: swapping from Card A to Card B closes Card A cleanly.
		for _, sibID := range siblingIDs {
			if sibID == itemID {
				continue
			}
			delete(app.activityItemExpanded, activityDetailKey(foldKey, sibID))
		}
		app.activityItemExpanded[detailKey] = !wasOpen
		app.notifyTimeline()
	}

	cardKey := fmt.Sprintf("colleague-card-%d-%s", msg.ID, itemID)
	avatarKey := fmt.Sprintf("colleague-avatar-%d-%s", msg.ID, itemID)

	if wide {
		renderWideContents := func(expandable bool) {
			app.renderColleagueAvatarBox(avatarKey, msg, itemID, fallbackIdx)

			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(SpaceTight), s.Align(s.Center)).Children(func() {
					ui.Text(displayNameFn).
						Style(
							s.Font(platformChatFont()),
							s.FontSize(chatRowFontSize),
							s.FontWeight(s.Semibold),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.Text),
						).
						TruncateMiddle().
						Tooltip(displayNameFn)

					ui.DynamicOn(func() cardMetaKey {
						return resolveCardMetaKey(false)
					}, func(mk cardMetaKey) {
						if mk.harness == "" && mk.text == "" {
							return
						}
						ui.Row().Style(s.Align(s.Center), s.Gap(Space1), s.MinWidth(0), s.Grow(1)).Children(func() {
							ui.Text("·").Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted),
							)
							if mk.harness != "" {
								_, hLabel := harnessMarkAndShortName(mk.harness)
								logoEl := renderBrandLogo(protocol.ResolveHarnessBrand(mk.harness), 13).
									Label(hLabel).
									Style(s.TextColor(s.Palette.TextMuted))
								if mk.tooltip != "" {
									logoEl.Tooltip(mk.tooltip)
								}
							}
							if mk.text != "" {
								txtEl := ui.Text(mk.text).
									Style(
										s.Font(platformChatFont()),
										s.FontSize(chatBadgeFontSize),
										s.SingleLine(true),
										s.MinWidth(0),
										s.Grow(1),
										s.TextColor(s.Palette.TextMuted),
									).
									TruncateMiddle()
								if mk.tooltip != "" {
									txtEl.Tooltip(mk.tooltip)
								}
							}
						})
					})
				})

				ui.Show(func() bool { return summaryFn() != "" }, func() {
					ui.Text(summaryFn).
						Style(
							s.Font(platformChatFont()),
							s.FontSize(chatDetailFontSize),
							s.SingleLine(true),
							s.MinWidth(0),
							s.Width(s.Fill),
							s.TextColor(s.Palette.TextMuted),
						).
						TruncateMiddle()
				})
			})

			ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
				ui.Text(phaseLabelFn).
					Style(
						s.Font(platformChatFont()),
						s.FontSize(chatBadgeFontSize),
						s.FontWeight(s.Medium),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(phaseColorFn),
					)
				ui.Show(func() bool { return durFn() != "" }, func() {
					ui.Text(durFn).
						Style(
							s.FontSize(chatBadgeFontSize),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
						)
				})
				if expandable {
					app.renderDisclosureChevron(expandedFn)
				}
			})
		}

		ui.DynamicOn(func() bool {
			app.timelineRev.Get()
			return hasDetailsFn()
		}, func(expandable bool) {
			baseStyle := []s.Attr{
				s.Width(s.Fill),
				s.MinWidth(0),
				s.Padding(Space2, SpaceSnug),
				s.Gap(SpaceSnug),
				s.Align(s.Center),
				s.Radius(NestedRadius(RadiusCard, Space1)),
				s.Overflow(s.Clip),
				cardStyleAttr,
			}
			if !expandable {
				ui.Row().Key(cardKey).
					Role(ui.RoleGroup).
					Label(displayNameFn).
					Style(baseStyle...).
					Children(func() {
						renderWideContents(false)
					})
				return
			}
			card := ui.Row().Key(cardKey).
				Role(ui.RoleButton).
				Expanded(expandedFn).
				Label(displayNameFn).
				Focusable().
				KeepFocus().
				TabStop(false).
				Style(append(baseStyle, s.Cursor(s.CursorPointer), transitionInteractiveColors().attr())...).
				OnClick(onCardClick)
			card.Children(func() {
				renderWideContents(true)
			})
		})
		return
	}

	// Compact 2-column Colleague Card
	renderCompactContents := func(expandable bool) {
		// Row 1: Avatar+Ring + DisplayName + Phase
		ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(Space2), s.Align(s.Center)).Children(func() {
			app.renderColleagueAvatarBox(avatarKey, msg, itemID, fallbackIdx)
			ui.Text(displayNameFn).
				Style(
					s.Font(platformChatFont()),
					s.FontSize(chatRowFontSize),
					s.FontWeight(s.Semibold),
					s.SingleLine(true),
					s.MinWidth(0),
					s.Grow(1),
					s.TextColor(s.Palette.Text),
				).
				TruncateMiddle().
				Tooltip(displayNameFn)
			ui.Text(phaseLabelFn).
				Style(
					s.Font(platformChatFont()),
					s.FontSize(chatBadgeFontSize),
					s.FontWeight(s.Medium),
					s.SingleLine(true),
					s.NoShrink(true),
					s.TextColor(phaseColorFn),
				)
		})

		// Row 2: 1-2 line natural summary clamped cleanly at 2 lines.
		ui.Show(func() bool { return summaryFn() != "" }, func() {
			ui.Text(summaryFn).
				Style(
					s.Width(s.Fill),
					s.Font(platformChatFont()),
					s.FontSize(chatDetailFontSize),
					s.LineHeight(1.42),
					s.MaxLines(2),
					s.MinWidth(0),
					s.TextColor(s.Palette.TextMuted),
				)
		})

		ui.Spacer()

		// Row 3: Harness logo + concise role/model/effort meta + elapsed duration + caret
		ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(SpaceTight), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(func() cardMetaKey {
				return resolveCardMetaKey(true)
			}, func(mk cardMetaKey) {
				if mk.harness == "" && mk.text == "" {
					ui.Spacer()
					return
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(Space1), s.MinWidth(0), s.Grow(1)).Children(func() {
					if mk.harness != "" {
						_, hLabel := harnessMarkAndShortName(mk.harness)
						logoEl := renderBrandLogo(protocol.ResolveHarnessBrand(mk.harness), 13).
							Label(hLabel).
							Style(s.TextColor(s.Palette.TextMuted))
						if mk.tooltip != "" {
							logoEl.Tooltip(mk.tooltip)
						}
					}
					if mk.text != "" {
						txtEl := ui.Text(mk.text).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.SingleLine(true),
								s.MinWidth(0),
								s.Grow(1),
								s.TextColor(s.Palette.TextMuted),
							).
							TruncateMiddle()
						if mk.tooltip != "" {
							txtEl.Tooltip(mk.tooltip)
						}
					}
				})
			})

			ui.Show(func() bool { return durFn() != "" }, func() {
				ui.Text(durFn).
					Style(
						s.FontSize(chatBadgeFontSize),
						s.FontFeatures("tnum"),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
					)
			})
			if expandable {
				app.renderDisclosureChevron(expandedFn)
			}
		})
	}

	ui.DynamicOn(func() bool {
		app.timelineRev.Get()
		return hasDetailsFn()
	}, func(expandable bool) {
		baseStyle := []s.Attr{
			s.Grow(1),
			s.Basis(0),
			s.MinWidth(0),
			s.Padding(Space2, SpaceSnug),
			s.Gap(SpaceTight),
			s.Radius(NestedRadius(RadiusCard, Space1)),
			s.Overflow(s.Clip),
			cardStyleAttr,
		}
		if !expandable {
			ui.Column().Key(cardKey).
				Role(ui.RoleGroup).
				Label(displayNameFn).
				Style(baseStyle...).
				Children(func() {
					renderCompactContents(false)
				})
			return
		}
		card := ui.Column().Key(cardKey).
			Role(ui.RoleButton).
			Expanded(expandedFn).
			Label(displayNameFn).
			Focusable().
			KeepFocus().
			TabStop(false).
			Style(append(baseStyle, s.Cursor(s.CursorPointer), transitionInteractiveColors().attr())...).
			OnClick(onCardClick)
		card.Children(func() {
			renderCompactContents(true)
		})
	})
}

// -----------------------------------------------------------------------------
// Expanded Collaboration Ledger Drawer (Two-Voice Chronological Working Record)
// -----------------------------------------------------------------------------

func (app *App) renderColleagueLedgerDrawer(
	msg *timelineMessage,
	foldKey string,
	idx int,
	sa client.ActivityItem,
	typeCounts map[string]int,
	notchAlign float32,
) {
	c := ui.Current()
	spec := app.currentTheme()
	m := app.msgs()
	turnActive := msg != nil && !msg.Done
	displayName := colleagueDisplayName(m, sa, idx, typeCounts)
	monogram := colleagueMonogram(sa, displayName, idx)
	toneIdx := colleagueToneIndex(sa, idx)
	tone := colleagueToneColor(spec, toneIdx)
	leadCol := spec.UI.Accent
	if !leadCol.IsSet() {
		leadCol = s.Palette.Accent
	}
	phase := resolveSubagentPhase(sa)
	live := isSubagentLive(sa, turnActive)
	bgWaiting := !live && app.isSubagentBgWaiting(msg, sa)
	phaseLbl, phaseCol := colleaguePhasePresentation(m, spec, sa, turnActive, bgWaiting)
	metaParts := colleagueMetaPartsForWorkspace(m, sa, app.activeProjectIsGit())
	durText := formatActivityDuration(sa.DurationMs)
	detailKey := activityDetailKey(foldKey, sa.ID)
	rulesKey := detailKey + "|rules"
	rawKey := detailKey + "|raw"

	copyTarget := fmt.Sprintf("collab-transcript-%d-%s", msg.ID, sa.ID)
	isCopiedFn := func() bool {
		app.overlayRev.Get()
		return app.pairCopyTarget == copyTarget && c.Now().Before(app.pairCopyUntil)
	}
	copyLabelFn := func() string {
		app.themeRev.Get()
		if isCopiedFn() {
			return app.msgs().TimelineActivityCopiedDetail()
		}
		return app.msgs().CollabCopyTranscript()
	}

	headerTint := spec.Tokens.CardBg.MixOklab(tone, 0.045).SRGB().Alpha(1.0)
	stitchCol := tone.Alpha(0.32)
	notchFill := spec.Tokens.TrayBg.MixOklab(tone, 0.09).SRGB().Alpha(1.0)

	ui.Column().Key(fmt.Sprintf("collab-ledger-wrap-%d-%s", msg.ID, sa.ID)).
		Style(s.Width(s.Fill), s.Gap(0), transitionDisclosureBody().attr()).
		Children(func() {
			// Geometric pointer notch aligned directly beneath the selected card.
			ui.Box().Key(fmt.Sprintf("collab-notch-%d-%s", msg.ID, sa.ID)).
				AccessHidden(true).
				Style(s.Width(s.Fill), s.Height(6)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					drawColleaguePointerNotch(p, r, notchAlign, notchFill, tone.Alpha(0.48))
				})

			ui.Column().Key(fmt.Sprintf("collab-ledger-%d-%s", msg.ID, sa.ID)).
				Style(
					s.Width(s.Fill),
					s.Radius(NestedRadius(RadiusCard, Space2)),
					s.Overflow(s.Clip),
					s.Background(spec.Tokens.TrayBg),
					s.BorderWidth(1),
					s.BorderColor(tone.Alpha(0.45)),
				).
				Children(func() {
					// 1. Ledger Header Bar: (主) ─ ─ ◆ ─▸ (ME) DisplayName · meta | phase · duration · Copy transcript
					ui.Row().Key(fmt.Sprintf("collab-ledger-hdr-%d-%s", msg.ID, sa.ID)).
						Style(
							s.Width(s.Fill),
							s.MinWidth(0),
							s.Padding(Space2, Space3),
							s.Gap(Space2),
							s.Align(s.Center),
							s.Wrap(true),
							s.Background(headerTint),
							s.BorderWidth(0, 0, 1, 0),
							s.BorderColor(spec.Tokens.HairlineBorder),
						).
						Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceHair)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(SpaceTight), s.Align(s.Center)).Children(func() {
									app.renderSmallMonogramBadge(m.CollabLeadMonogram(), leadCol)
									var bridgeProgress float32 = 1
									bridgeBox := ui.Box().AccessHidden(true).
										Style(s.Width(30), s.Height(14), s.NoShrink(true))
									app.bindShuttleMountSweep(c, bridgeBox, &bridgeProgress)
									bridgeBox.Draw(func(p *ui.Painter, r ui.Rect) {
										drawColleagueHandoffBridgeProgress(p, r, leadCol, tone, bridgeProgress)
									})
									app.renderSmallMonogramBadge(monogram, tone)
									ui.Text(displayName).
										Style(
											s.Font(platformChatFont()),
											s.FontSize(chatRowFontSize),
											s.FontWeight(s.Semibold),
											s.SingleLine(true),
											s.MinWidth(0),
											s.Grow(1),
											s.TextColor(s.Palette.Text),
										).
										TruncateMiddle().
										Tooltip(displayName)
								})
								if len(metaParts) > 0 {
									ui.Text(strings.Join(metaParts, " · ")).
										Style(
											s.Font(platformChatFont()),
											s.FontSize(chatBadgeFontSize),
											s.SingleLine(true),
											s.MinWidth(0),
											s.TextColor(s.Palette.TextMuted),
										).
										TruncateMiddle()
								}
							})

							ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(SpaceTight)).Children(func() {
								ui.Text(phaseLbl).
									Style(
										s.Font(platformChatFont()),
										s.FontSize(chatBadgeFontSize),
										s.FontWeight(s.Medium),
										s.SingleLine(true),
										s.NoShrink(true),
										s.TextColor(phaseCol),
									)
								if durText != "" {
									ui.Text("· "+durText).
										Style(
											s.FontSize(chatBadgeFontSize),
											s.FontFeatures("tnum"),
											s.SingleLine(true),
											s.NoShrink(true),
											s.TextColor(s.Palette.TextMuted),
										)
								}
								copyBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-collab-copy-%d-%s", msg.ID, sa.ID)).
									Role(ui.RoleButton).
									Group().
									Label(copyLabelFn).
									KeepFocus().
									TabStop(false).
									Style(
										s.NoShrink(true),
										s.Padding(SpaceHair, SpaceTight),
										s.Radius(RadiusSM),
										s.Cursor(s.CursorPointer),
										transitionInteractiveColors().attr(),
										s.Dynamic(func() s.Attr {
											app.themeRev.Get()
											copied := isCopiedFn()
											curSpec := app.currentTheme()
											if copied {
												return s.Of(
													s.Background(curSpec.Tokens.StatusDone.Alpha(0.14)),
													s.BorderWidth(0),
												)
											}
											return s.Of(
												s.Background(curSpec.Tokens.SecondaryBtnBg),
												s.BorderWidth(0),
												s.Hover(s.Background(curSpec.Tokens.SecondaryBtnHover)),
												s.Pressed(s.Background(curSpec.Tokens.SecondaryBtnActive)),
											)
										}),
									)
								copyBtn.OnClick(func() {
									if txt := formatColleagueTranscriptCopyText(app.msgs(), sa, displayName, turnActive, bgWaiting); txt != "" {
										app.writeClipboardText(txt)
										app.markCopiedFeedback(copyTarget)
									}
								})
								copyBtn.Children(func() {
									ui.Text(copyLabelFn).Style(
										s.Font(platformChatFont()),
										s.FontSize(chatBadgeFontSize),
										s.FontWeight(s.Medium),
										s.SingleLine(true),
										s.Dynamic(func() s.Attr {
											app.themeRev.Get()
											if isCopiedFn() {
												return s.TextColor(app.currentTheme().Tokens.StatusDone)
											}
											return s.Of(
												s.TextColor(s.Palette.TextMuted),
												s.GroupHover(s.TextColor(s.Palette.Text)),
												s.GroupPressed(s.TextColor(s.Palette.Text)),
											)
										}),
									)
								})
								if sa.Collab != nil {
									if childID := strings.TrimSpace(sa.Collab.ChildSessionID); childID != "" && app.canInspectChildSubagent(childID) {
										inspectLabelFn := func() string {
											app.themeRev.Get()
											return app.msgs().SubagentTrayActionInspect()
										}
										inspectBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-collab-inspect-%d-%s", msg.ID, sa.ID)).
											Role(ui.RoleButton).
											Group().
											Label(inspectLabelFn).
											KeepFocus().
											TabStop(false).
											Style(
												s.NoShrink(true),
												s.Padding(SpaceHair, SpaceTight),
												s.Radius(RadiusSM),
												s.Cursor(s.CursorPointer),
												transitionInteractiveColors().attr(),
												s.Dynamic(func() s.Attr {
													app.themeRev.Get()
													curSpec := app.currentTheme()
													return s.Of(
														s.Background(curSpec.Tokens.SecondaryBtnBg),
														s.BorderWidth(0),
														s.Hover(s.Background(curSpec.Tokens.SecondaryBtnHover)),
														s.Pressed(s.Background(curSpec.Tokens.SecondaryBtnActive)),
													)
												}),
											)
										inspectBtn.OnClick(func() {
											app.openChildSubagentThread(childID)
										})
										inspectBtn.Children(func() {
											ui.Text(inspectLabelFn).Style(
												s.Font(platformChatFont()),
												s.FontSize(chatBadgeFontSize),
												s.FontWeight(s.Medium),
												s.SingleLine(true),
												s.TextColor(s.Palette.Text),
											)
										})
									}
								}
							})
						})

					// 1b. Calm unboxed Run Telemetry Strip (config + cost + speed + tokens + duration/TTFT).
					app.renderColleagueTelemetryStrip(spec, m, msg.ID, sa)

					// 2. Two-Voice Chronological Ledger Body joined by Selvedge vertical running stitch.
					ui.ScrollView().Key(fmt.Sprintf("collab-ledger-scroll-%d-%s", msg.ID, sa.ID)).
						Style(
							s.Width(s.Fill),
							s.MaxHeight(colleagueLedgerMaxBodyHeight),
							s.Padding(SpaceSnug, Space3),
						).
						Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
								// Entry 1: Lead Assignment
								app.renderLedgerEntryRow(
									fmt.Sprintf("collab-assign-%d-%s", msg.ID, sa.ID),
									m.CollabLeadMonogram(),
									leadCol,
									m.CollabLeadName(),
									m.CollabVerbAssigned(displayName),
									s.Palette.TextMuted,
									formatCollabTimestamp(sa.StartedAt),
									true, // stitch continues down to follow-ups / colleague status
									stitchCol,
									func() {
										app.renderColleagueAssignmentBody(spec, m, msg.ID, sa, displayName, rulesKey)
									},
								)

								// Entries 2..K: Linked Follow-ups (send_message)
								if sa.Collab != nil && len(sa.Collab.FollowUps) > 0 {
									for fi, fu := range sa.Collab.FollowUps {
										fuText := strings.TrimSpace(fu.Text)
										if fuText == "" {
											continue
										}
										app.renderLedgerEntryRow(
											fmt.Sprintf("collab-fu-%d-%s-%d", msg.ID, sa.ID, fi),
											m.CollabLeadMonogram(),
											leadCol,
											m.CollabLeadName(),
											m.CollabVerbFollowup(),
											s.Palette.TextMuted,
											formatCollabTimestamp(fu.At),
											true, // stitch continues down to colleague reply/status
											stitchCol,
											func() {
												app.renderCollabProse(spec, fuText, false)
											},
										)
									}
								}

								// Final Entry: Colleague Status / Handoff
								var verb string
								verbCol := s.Palette.TextMuted
								replyTime := ""
								switch {
								case phase == "pending":
									verb = m.CollabPhasePending()
									verbCol = spec.Tokens.StatusApproval
								case live:
									verb = m.CollabVerbWorking()
									verbCol = spec.Tokens.StatusWorking
								case phase == "dispatched" && bgWaiting:
									verb = m.CollabPhaseBackground()
									verbCol = spec.Tokens.StatusWorking
									if verbCol.A == 0 && spec.UI != nil {
										verbCol = spec.UI.Accent
									}
								case phase == "dispatched":
									verb = m.CollabVerbDispatched()
								case phase == "failed":
									verb = m.CollabVerbBlocked()
									verbCol = spec.Tokens.StatusFailed
								default:
									verb = m.CollabVerbHandoff()
									verbCol = spec.Tokens.StatusDone
									replyTime = formatCollabTimestamp(sa.UpdatedAt)
								}

								app.renderLedgerEntryRow(
									fmt.Sprintf("collab-reply-%d-%s", msg.ID, sa.ID),
									monogram,
									tone,
									displayName,
									verb,
									verbCol,
									replyTime,
									false, // terminal entry: no dangling stitch below
									stitchCol,
									func() {
										app.renderColleagueReplyBody(spec, m, msg.ID, sa, tone, phase, live, bgWaiting)
									},
								)
							})
						})

					// 3. Quiet Footer: Progressive Raw Payload Disclosure + quick-collapse button
					app.renderCollabRawFooter(spec, msg.ID, idx, sa, rawKey, fmt.Sprintf("btn-collab-ledger-collapse-%d-%s", msg.ID, sa.ID), func() {
						if app.activityItemExpanded == nil {
							return
						}
						if app.activityItemExpanded[detailKey] {
							app.activityItemExpanded[detailKey] = false
							app.notifyTimeline()
						}
					})
				})
		})
}

func (app *App) renderColleagueTelemetryStrip(
	spec ThemeSpec,
	m locales.Messages,
	msgID int,
	sa client.ActivityItem,
) {
	if !colleagueShouldShowTelemetryStrip(sa) {
		return
	}
	col := sa.Collab
	locale := app.effectiveLocale()

	hk := colleagueHarnessKind(sa)
	modelStr := colleagueEffectiveModel(sa)
	effortStr := strings.TrimSpace(col.Effort)
	roleStr := strings.TrimSpace(col.Role)

	var cfgParts []string
	if hk != "" {
		_, hLabel := harnessMarkAndShortName(hk)
		cfgParts = append(cfgParts, hLabel)
	}
	if modelStr != "" {
		cfgParts = append(cfgParts, modelStr)
	}
	if effortStr != "" {
		cfgParts = append(cfgParts, effortStr)
	}
	cfgText := strings.Join(cfgParts, " · ")

	met := col.Metrics
	costText, costEstimated := formatSubagentCostUSD(met)

	var tps float64
	var speedText string
	var tier client.ThroughputTier
	if met != nil && met.TokensPerSec > 0 {
		tps = met.TokensPerSec
		speedText = client.FormatThroughputTPS(tps, false)
		tier = met.ThroughputTier
		if tier == "" {
			tier = client.ThroughputSpeedTier(tps)
		}
	}

	totalTokText, tokDetailText := formatSubagentTokenBreakdown(m, met, locale)

	var durText, ttftText string
	if met != nil {
		if met.DurationMs > 0 {
			durText = client.FormatTurnDurationMs(met.DurationMs)
		}
		if met.TTFTMs > 0 {
			ttftText = m.TimelineTurnMetricsDetailTtft(client.FormatTurnDurationMs(met.TTFTMs))
		}
	}

	hasConfig := hk != "" || cfgText != "" || roleStr != ""
	hasCost := costText != ""
	hasSpeed := speedText != ""
	hasTokens := totalTokText != ""
	hasTiming := durText != "" || ttftText != ""
	if !hasConfig && !hasCost && !hasSpeed && !hasTokens && !hasTiming {
		return
	}

	mutedCol := s.Palette.TextMuted
	if spec.UI != nil && spec.UI.TextMuted.IsSet() {
		mutedCol = spec.UI.TextMuted
	}

	ui.Row().Key(fmt.Sprintf("collab-telemetry-%d-%s", msgID, sa.ID)).
		Style(
			s.Width(s.Fill),
			s.Padding(SpaceTight, Space3),
			s.Gap(Space2),
			s.Wrap(true),
			s.Align(s.Center),
			s.Background(spec.Tokens.CardBg),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(spec.Tokens.HairlineBorder),
		).
		Children(func() {
			renderedAny := false
			emitSep := func() {
				if renderedAny {
					ui.Text("·").Style(
						s.FontSize(chatBadgeFontSize),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(s.Palette.TextMuted),
					)
				}
				renderedAny = true
			}

			// 1. Config: 13px BrandLogo + Harness · Model · Effort + subtle role label badge
			if hasConfig {
				emitSep()
				ui.Row().Style(s.Align(s.Center), s.Gap(Space1), s.Wrap(true)).Children(func() {
					if hk != "" {
						_, hLabel := harnessMarkAndShortName(hk)
						renderBrandLogo(protocol.ResolveHarnessBrand(hk), 13).
							Label(hLabel).
							Tooltip(colleagueConfigTooltipForWorkspace(m, sa, app.activeProjectIsGit())).
							Style(s.TextColor(s.Palette.TextMuted))
					}
					if cfgText != "" {
						ui.Text(cfgText).Style(
							s.Font(platformChatFont()),
							s.FontSize(chatBadgeFontSize),
							s.FontWeight(s.Medium),
							s.SingleLine(true),
							s.TextColor(s.Palette.Text),
						)
					}
					if roleStr != "" {
						ui.Text(roleStr).
							Tooltip(m.CollabTelemetryRoleLabel(roleStr)).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.SingleLine(true),
								s.NoShrink(true),
								s.Padding(1, SpaceTight),
								s.Radius(RadiusSM),
								s.TextColor(s.Palette.TextMuted),
								s.Background(spec.Tokens.TrayBg),
								s.BorderWidth(1),
								s.BorderColor(spec.Tokens.HairlineBorder),
							)
					}
				})
			}

			// 2. Cost: only when non-zero or known cost source with tokens (prefix ~ when estimated)
			if hasCost {
				emitSep()
				costTip := m.CollabTelemetryCostReportedTooltip(costText)
				if costEstimated {
					costTip = m.CollabTelemetryCostEstimatedTooltip(costText)
				}
				ui.Text(costText).
					Key(fmt.Sprintf("collab-telemetry-cost-%d-%s", msgID, sa.ID)).
					Tooltip(costTip).
					Style(
						s.Font(platformChatFont()),
						s.FontSize(chatBadgeFontSize),
						s.FontWeight(s.Medium),
						s.FontFeatures("tnum"),
						s.SingleLine(true),
						s.NoShrink(true),
						s.TextColor(s.Palette.Text),
					)
			}

			// 3. Speed: 5-bar logarithmic micro throughput meter + tok/s colored by ThroughputTier
			if hasSpeed {
				emitSep()
				tierCol := ThroughputTierColor(spec, tier)
				ui.Row().Style(s.Align(s.Center), s.Gap(Space1), s.NoShrink(true)).Children(func() {
					ui.Box().Key(fmt.Sprintf("collab-telemetry-gauge-%d-%s", msgID, sa.ID)).
						AccessHidden(true).
						Style(
							s.Width(turnMetricsGaugeW),
							s.Height(turnMetricsGaugeH),
							s.NoShrink(true),
						).
						Draw(func(p *ui.Painter, r ui.Rect) {
							drawThroughputBars(p, r, tps, tierCol, mutedCol, false, false, true)
						})
					ui.Text(speedText).
						Key(fmt.Sprintf("collab-telemetry-speed-%d-%s", msgID, sa.ID)).
						Style(
							s.Font(platformChatFont()),
							s.FontSize(chatBadgeFontSize),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(tierCol),
						)
				})
			}

			// 4. Tokens: locale-aware compact total + lightweight non-zero breakdown
			if hasTokens {
				emitSep()
				ui.Row().Style(s.Align(s.Center), s.Gap(Space1), s.Wrap(true)).Children(func() {
					ui.Text(totalTokText).
						Key(fmt.Sprintf("collab-telemetry-tokens-%d-%s", msgID, sa.ID)).
						Style(
							s.Font(platformChatFont()),
							s.FontSize(chatBadgeFontSize),
							s.FontFeatures("tnum"),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.Text),
						)
					if tokDetailText != "" {
						ui.Text(tokDetailText).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
					}
				})
			}

			// 5. Duration & TTFT (only when > 0)
			if hasTiming {
				emitSep()
				ui.Row().Style(s.Align(s.Center), s.Gap(Space1), s.NoShrink(true)).Children(func() {
					if durText != "" {
						ui.Text(durText).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted),
							)
					}
					if durText != "" && ttftText != "" {
						ui.Text("·").Style(
							s.FontSize(chatBadgeFontSize),
							s.SingleLine(true),
							s.NoShrink(true),
							s.TextColor(s.Palette.TextMuted),
						)
					}
					if ttftText != "" {
						ui.Text(ttftText).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.FontFeatures("tnum"),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.TextMuted),
							)
					}
				})
			}
		})
}

func (app *App) renderLedgerEntryRow(
	key string,
	monogram string,
	badgeCol s.Color,
	speakerName string,
	verb string,
	verbCol s.Color,
	timeText string,
	showStitchBelow bool,
	stitchCol s.Color,
	bodyFn func(),
) {
	bottomPad := Space3
	if !showStitchBelow {
		bottomPad = Space1
	}

	ui.Row().Key(key).
		Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(Space2)).
		Children(func() {
			gutter := ui.Column().
				Style(s.Width(20), s.NoShrink(true), s.Align(s.Center))
			if showStitchBelow {
				gutter.Draw(func(p *ui.Painter, r ui.Rect) {
					drawColleagueLedgerStitch(p, r, stitchCol)
				})
			}
			gutter.Children(func() {
				app.renderSmallMonogramBadge(monogram, badgeCol)
			})

			ui.Column().
				Style(
					s.Grow(1),
					s.MinWidth(0),
					s.Gap(SpaceTight),
					s.Padding(0, 0, bottomPad, 0),
				).
				Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(SpaceTight), s.Align(s.Center)).Children(func() {
						ui.Text(speakerName).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatDetailFontSize),
								s.FontWeight(s.Semibold),
								s.SingleLine(true),
								s.NoShrink(true),
								s.TextColor(s.Palette.Text),
							)
						if verb != "" {
							ui.Text(verb).
								Style(
									s.Font(platformChatFont()),
									s.FontSize(chatDetailFontSize),
									s.SingleLine(true),
									s.MinWidth(0),
									s.Grow(1),
									s.TextColor(verbCol),
								).
								TruncateMiddle()
						} else {
							ui.Spacer()
						}
						if timeText != "" {
							ui.Text(timeText).
								Style(
									s.FontSize(chatBadgeFontSize),
									s.FontFeatures("tnum"),
									s.SingleLine(true),
									s.NoShrink(true),
									s.TextColor(s.Palette.TextMuted),
								)
						}
					})

					if bodyFn != nil {
						bodyFn()
					}
				})
		})
}

func (app *App) renderColleagueAssignmentBody(
	spec ThemeSpec,
	m locales.Messages,
	msgID int,
	sa client.ActivityItem,
	displayName string,
	rulesKey string,
) {
	col := sa.Collab
	inlineSecs, ruleSecs := splitCollabBriefSections(col)

	// When OMP fan-out carries multiple structured SubTasks, avoid duplicating the
	// synthesized bullet list: render non-task context sections + structured subtask cards.
	hasMultiSubTasks := col != nil && len(col.SubTasks) > 1
	renderedAnyBrief := false

	if len(inlineSecs) > 0 {
		for si, sec := range inlineSecs {
			if hasMultiSubTasks && strings.EqualFold(sec.Kind, "task") {
				continue
			}
			renderedAnyBrief = true
			ui.Column().Key(fmt.Sprintf("collab-sec-%d-%s-%d", msgID, sa.ID, si)).
				Style(s.Width(s.Fill), s.Gap(SpaceHair)).
				Children(func() {
					if lbl := collabSectionHeadingLabel(m, sec); lbl != "" {
						ui.Text(lbl).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.FontWeight(s.Semibold),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
					}
					app.renderCollabProse(spec, sec.Body, false)
				})
		}
	} else if col != nil && strings.TrimSpace(col.Brief) != "" && !hasMultiSubTasks {
		renderedAnyBrief = true
		app.renderCollabProse(spec, col.Brief, false)
	}

	if col != nil && len(col.SubTasks) > 0 && (hasMultiSubTasks || !renderedAnyBrief) {
		renderedAnyBrief = true
		ui.Column().Key(fmt.Sprintf("collab-subtasks-%d-%s", msgID, sa.ID)).
			Style(s.Width(s.Fill), s.Gap(Space1)).
			Children(func() {
				ui.Text(m.CollabSubtasksHeader(len(col.SubTasks))).
					Style(
						s.Font(platformChatFont()),
						s.FontSize(chatBadgeFontSize),
						s.FontWeight(s.Semibold),
						s.SingleLine(true),
						s.TextColor(s.Palette.TextMuted),
					)
				for ti, st := range col.SubTasks {
					ui.Column().Key(fmt.Sprintf("collab-st-%d-%s-%d", msgID, sa.ID, ti)).
						Style(
							s.Width(s.Fill),
							s.Padding(Space1+1, Space2),
							s.Gap(SpaceHair),
							s.Radius(RadiusSM),
							s.Background(spec.Tokens.CardBg),
							s.BorderWidth(0),
						).
						Children(func() {
							if st.Name != "" || st.Agent != "" {
								ui.Row().Style(s.Width(s.Fill), s.Gap(SpaceTight), s.Align(s.Center)).Children(func() {
									if st.Name != "" {
										ui.Text(st.Name).
											Style(
												s.Font(platformChatFont()),
												s.FontSize(chatDetailFontSize),
												s.FontWeight(s.Semibold),
												s.SingleLine(true),
												s.MinWidth(0),
												s.Grow(1),
												s.TextColor(s.Palette.Text),
											).
											TruncateMiddle()
									}
									if st.Agent != "" {
										ui.Text(st.Agent).
											Style(
												s.Font(platformChatFont()),
												s.FontSize(chatBadgeFontSize),
												s.SingleLine(true),
												s.NoShrink(true),
												s.Padding(1, SpaceTight),
												s.Radius(RadiusSM),
												s.TextColor(s.Palette.TextMuted),
												s.Background(spec.Tokens.TrayBg),
											)
									}
								})
							}
							if st.Task != "" {
								ui.Text(st.Task).
									Selectable().
									Style(
										s.Font(platformChatFont()),
										s.FontSize(chatDetailFontSize),
										s.LineHeight(1.45),
										s.TextColor(s.Palette.TextMuted),
									)
							}
						})
				}
			})
	}

	if !renderedAnyBrief {
		if sum := colleagueSummary(sa, displayName); sum != "" {
			app.renderCollabProse(spec, sum, false)
		}
	}

	if col != nil && col.BriefTruncated {
		origBytes := col.BriefOriginalBytes
		if origBytes <= 0 {
			origBytes = len(col.Brief)
		}
		ui.Text(m.CollabBriefTruncated(formatCollabByteSize(origBytes))).
			Style(
				s.Font(platformChatFont()),
				s.FontSize(chatBadgeFontSize),
				s.TextColor(s.Palette.TextMuted),
			)
	}

	// Folded Ground Rules disclosure (collapsed by default; never silently deleted).
	if len(ruleSecs) > 0 {
		rulesOpenFn := func() bool {
			app.timelineRev.Get()
			return app.isActivityItemExpanded(rulesKey)
		}
		rulesLabelFn := func() string {
			app.timelineRev.Get()
			app.themeRev.Get()
			prefix := "▸ "
			if app.isActivityItemExpanded(rulesKey) {
				prefix = "▾ "
			}
			return prefix + app.msgs().CollabRulesFold(len(ruleSecs))
		}
		rulesBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-collab-rules-%d-%s", msgID, sa.ID)).
			Role(ui.RoleButton).
			Expanded(rulesOpenFn).
			Label(rulesLabelFn).
			KeepFocus().
			TabStop(false).
			Style(
				s.Padding(SpaceHair+1, Space2),
				s.Radius(RadiusSM),
				s.Cursor(s.CursorPointer),
				transitionInteractiveColors().attr(),
				s.Dynamic(func() s.Attr {
					app.themeRev.Get()
					curSpec := app.currentTheme()
					return s.Of(
						s.Background(curSpec.Tokens.SecondaryBtnBg),
						s.BorderWidth(0),
						s.Hover(s.Background(curSpec.Tokens.SecondaryBtnHover)),
						s.Pressed(s.Background(curSpec.Tokens.SecondaryBtnActive)),
					)
				}),
			)
		rulesBtn.OnClick(func() {
			if app.activityItemExpanded == nil {
				app.activityItemExpanded = make(map[string]bool)
			}
			app.activityItemExpanded[rulesKey] = !app.activityItemExpanded[rulesKey]
			app.notifyTimeline()
		})
		rulesBtn.Children(func() {
			ui.Text(rulesLabelFn).
				Style(
					s.Font(platformChatFont()),
					s.FontSize(chatBadgeFontSize),
					s.FontWeight(s.Medium),
					s.SingleLine(true),
					s.TextColor(s.Palette.TextMuted),
				)
		})

		ui.Show(rulesOpenFn, func() {
			ui.Column().Key(fmt.Sprintf("collab-rules-body-%d-%s", msgID, sa.ID)).
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceTight, Space2),
					s.Gap(SpaceTight),
					s.Radius(RadiusSM),
					s.Background(spec.Tokens.CardBg),
					s.BorderWidth(0),
				).
				Children(func() {
					for ri, rs := range ruleSecs {
						ui.Column().Key(fmt.Sprintf("collab-rule-sec-%d-%s-%d", msgID, sa.ID, ri)).
							Style(s.Width(s.Fill), s.Gap(SpaceHair)).
							Children(func() {
								if h := strings.TrimSpace(rs.Heading); h != "" {
									ui.Text(h).
										Style(
											s.Font(platformChatFont()),
											s.FontSize(chatBadgeFontSize),
											s.FontWeight(s.Semibold),
											s.TextColor(s.Palette.TextMuted),
										)
								}
								app.renderCollabProse(spec, rs.Body, true)
							})
					}
				})
		})
	}

	// Referenced file pills (matching PeerCard artifact pill craft, clickable via handleMarkdownLink).
	if files := formatActivityFileEntries(sa); len(files) > 0 {
		ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Wrap(true)).Children(func() {
			for fi, f := range files {
				fileLabel := f.label
				fileTip := f.tooltip
				btn := ui.ButtonBase().Key(fmt.Sprintf("collab-file-%d-%s-%d", msgID, sa.ID, fi)).
					Role(ui.RoleButton).
					Label(fileLabel).
					Tooltip(fileTip).
					KeepFocus().
					TabStop(false).
					Style(
						s.Align(s.Center),
						s.Gap(Space1),
						s.MinWidth(0),
						s.MaxWidth(240),
						s.Padding(1, SpaceTight),
						s.Radius(RadiusSM),
						s.Background(spec.Tokens.CardBg),
						s.BorderWidth(0),
						s.Cursor(s.CursorPointer),
						transitionInteractiveColors().attr(),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
					)
				btn.Children(func() {
					ui.Box().AccessHidden(true).
						Style(s.Width(8), s.Height(10), s.NoShrink(true)).
						Draw(func(p *ui.Painter, r ui.Rect) {
							drawPeerFileGlyph(p, r, s.Palette.TextMuted)
						})
					ui.Text(fileLabel).
						Style(
							s.FontSize(chatBadgeFontSize),
							s.SingleLine(true),
							s.MinWidth(0),
							s.TextColor(s.Palette.TextMuted),
						).
						TruncateMiddle()
				})
				btn.OnClick(func() {
					app.handleMarkdownLink(fileLabel)
				})
			}
		})
	}
}

func (app *App) renderColleagueReplyBody(
	spec ThemeSpec,
	m locales.Messages,
	msgID int,
	sa client.ActivityItem,
	tone s.Color,
	phase string,
	live bool,
	bgWaiting bool,
) {
	c := ui.Current()
	col := sa.Collab

	renderUpdates := func() {
		if col == nil || len(col.Updates) == 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
			for uiIdx, upd := range col.Updates {
				txt := strings.TrimSpace(upd.Text)
				if txt == "" {
					continue
				}
				ui.Text("· "+txt).
					Key(fmt.Sprintf("collab-upd-%d-%s-%d", msgID, sa.ID, uiIdx)).
					Selectable().
					Style(
						s.Font(platformChatFont()),
						s.FontSize(chatDetailFontSize),
						s.TextColor(s.Palette.TextMuted),
					)
			}
		})
	}

	switch {
	case phase == "pending":
		ui.Text(m.CollabPhasePending()).
			Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.TextColor(spec.Tokens.StatusApproval))

	case live:
		ui.Row().Style(s.Width(s.Fill), s.Gap(SpaceTight), s.Align(s.Center)).Children(func() {
			animate := app.shouldAnimateThinkingIn(c)
			reduceMotion := c.Preferences().ReduceMotion
			strokeW := GlyphStrokeWeight(spec.Dark)
			muted := spec.UI.TextMuted
			ui.Box().Key(fmt.Sprintf("collab-live-relay-%d-%s", msgID, sa.ID)).
				AccessHidden(true).
				Style(s.Width(18), s.Height(12), s.NoShrink(true)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					slow := !sa.StartedAt.IsZero() && !p.Now().IsZero() && p.Now().Sub(sa.StartedAt) > thinkingLoaderSlowAfter
					drawSubagentRelayLoader(p, r, tone, muted, strokeW, animate, reduceMotion, slow)
				})
			ui.Text(m.CollabWorkingPresence()).
				Style(
					s.Font(platformChatFont()),
					s.FontSize(chatDetailFontSize),
					s.MinWidth(0),
					s.Grow(1),
					s.TextColor(s.Palette.TextMuted),
				)
		})
		renderUpdates()

	case phase == "dispatched" && bgWaiting:
		ui.Row().Style(s.Width(s.Fill), s.Gap(SpaceTight), s.Align(s.Center)).Children(func() {
			animate := app.shouldAnimateThinkingIn(c)
			reduceMotion := c.Preferences().ReduceMotion
			strokeW := GlyphStrokeWeight(spec.Dark)
			muted := spec.UI.TextMuted
			ui.Box().Key(fmt.Sprintf("collab-bg-relay-%d-%s", msgID, sa.ID)).
				AccessHidden(true).
				Style(s.Width(18), s.Height(12), s.NoShrink(true)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					drawSubagentRelayLoader(p, r, tone.Alpha(0.60), muted, strokeW, animate, reduceMotion, true)
				})
			ui.Text(m.CollabBackgroundPresence()).
				Style(
					s.Font(platformChatFont()),
					s.FontSize(chatDetailFontSize),
					s.MinWidth(0),
					s.Grow(1),
					s.TextColor(s.Palette.TextMuted),
				)
		})
		renderUpdates()

	case phase == "dispatched":
		ui.Text(m.CollabDispatchedPresence()).
			Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.TextMuted))
		renderUpdates()

	case phase == "failed":
		errBody := ""
		if col != nil {
			errBody = strings.TrimSpace(col.Handoff)
		}
		if errBody == "" {
			errBody = strings.TrimSpace(sa.Output)
		}
		if errBody == "" {
			errBody = m.CollabPhaseFailed()
		}
		ui.Column().
			Style(
				s.Width(s.Fill),
				s.Padding(SpaceTight, Space2),
				s.Radius(RadiusSM),
				s.Background(spec.Tokens.StatusFailed.Alpha(0.08)),
				s.BorderWidth(0),
			).
			Children(func() {
				app.renderCollabProse(spec, errBody, false)
			})
		renderUpdates()

	default: // "reported"
		handoff := ""
		if col != nil {
			handoff = strings.TrimSpace(col.Handoff)
		}
		switch {
		case handoff != "":
			app.renderCollabProse(spec, handoff, false)
		case col != nil && len(col.Updates) > 0:
			renderUpdates()
		case strings.TrimSpace(sa.Output) != "":
			app.renderCollabProse(spec, sa.Output, false)
		default:
			ui.Text(m.CollabPhaseReported()).
				Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.TextMuted))
		}
	}
}

func (app *App) renderCollabRawFooter(
	spec ThemeSpec,
	msgID, idx int,
	item client.ActivityItem,
	rawKey string,
	collapseKey string,
	onCollapseDrawer func(),
) {
	c := ui.Current()
	rawOpenFn := func() bool {
		app.timelineRev.Get()
		return app.isActivityItemExpanded(rawKey)
	}
	rawToggleLabelFn := func() string {
		app.timelineRev.Get()
		app.themeRev.Get()
		if app.isActivityItemExpanded(rawKey) {
			return "▾ " + app.msgs().CollabRawHide()
		}
		return "▸ " + app.msgs().CollabRawToggle()
	}

	rawCopyTarget := fmt.Sprintf("collab-raw-%d-%d-%s", msgID, idx, item.ID)
	rawCopiedFn := func() bool {
		app.overlayRev.Get()
		return app.pairCopyTarget == rawCopyTarget && c.Now().Before(app.pairCopyUntil)
	}
	rawCopyLabelFn := func() string {
		app.themeRev.Get()
		if rawCopiedFn() {
			return app.msgs().TimelineActivityCopiedDetail()
		}
		return app.msgs().TimelineActivityCopyDetail()
	}

	ui.Column().
		Style(
			s.Width(s.Fill),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(spec.Tokens.HairlineBorder),
		).
		Children(func() {
			ui.Row().
				Style(
					s.Width(s.Fill),
					s.Padding(SpaceHair, Space2, SpaceHair, Space2),
					s.Gap(Space1),
					s.Align(s.Center),
				).
				Children(func() {
					toggleBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-collab-raw-%d-%s", msgID, item.ID)).
						Role(ui.RoleButton).
						Expanded(rawOpenFn).
						Label(rawToggleLabelFn).
						KeepFocus().
						TabStop(false).
						Style(
							s.Grow(1),
							s.MinWidth(0),
							s.Height(22),
							s.Padding(0, SpaceTight),
							s.Align(s.Center),
							s.Radius(RadiusSM),
							s.Cursor(s.CursorPointer),
							transitionInteractiveColors().attr(),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Pressed(s.Background(spec.Tokens.MenuSelectedBg)),
						)
					toggleBtn.OnClick(func() {
						if app.activityItemExpanded == nil {
							app.activityItemExpanded = make(map[string]bool)
						}
						app.activityItemExpanded[rawKey] = !app.activityItemExpanded[rawKey]
						app.notifyTimeline()
					})
					toggleBtn.Children(func() {
						ui.Text(rawToggleLabelFn).
							Style(
								s.Font(platformChatFont()),
								s.FontSize(chatBadgeFontSize),
								s.FontWeight(s.Medium),
								s.SingleLine(true),
								s.TextColor(s.Palette.TextMuted),
							)
					})

					if onCollapseDrawer != nil {
						ui.Show(func() bool {
							return !rawOpenFn()
						}, func() {
							app.renderInlineCollapseButton(collapseKey, onCollapseDrawer)
						})
					}
				})

			ui.Show(rawOpenFn, func() {
				tonalWell := s.Of(
					s.Background(spec.Tokens.CardBg),
					s.BorderWidth(0),
				)
				ui.Column().Key(fmt.Sprintf("collab-raw-body-%d-%s", msgID, item.ID)).
					Style(
						s.Width(s.Fill),
						s.Padding(Space1, Space3, Space2, Space3),
						s.Gap(Space1),
					).
					Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center), s.Wrap(true)).Children(func() {
							var meta []string
							if n := strings.TrimSpace(item.Name); n != "" {
								meta = append(meta, n)
							}
							if id := strings.TrimSpace(item.ID); id != "" {
								meta = append(meta, "id="+id)
							}
							if item.Collab != nil && strings.TrimSpace(item.Collab.ConversationID) != "" {
								meta = append(meta, "conv="+strings.TrimSpace(item.Collab.ConversationID))
							}
							if item.Collab != nil && strings.TrimSpace(item.Collab.ChildSessionID) != "" {
								meta = append(meta, "child="+strings.TrimSpace(item.Collab.ChildSessionID))
							}
							if len(meta) > 0 {
								ui.Text(strings.Join(meta, " · ")).
									Selectable().
									Style(
										s.Font(platformCodeFont()),
										s.FontSize(chatBadgeFontSize),
										s.MinWidth(0),
										s.Grow(1),
										s.TextColor(s.Palette.TextMuted),
									)
							} else {
								ui.Spacer()
							}
							rawCopyBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-collab-raw-copy-%d-%s", msgID, item.ID)).
								Role(ui.RoleButton).
								Group().
								Label(rawCopyLabelFn).
								KeepFocus().
								TabStop(false).
								Style(
									s.NoShrink(true),
									s.Padding(SpaceHair, SpaceTight),
									s.Radius(RadiusSM),
									s.Cursor(s.CursorPointer),
									transitionInteractiveColors().attr(),
									s.Dynamic(func() s.Attr {
										app.themeRev.Get()
										copied := rawCopiedFn()
										curSpec := app.currentTheme()
										if copied {
											return s.Of(
												s.Background(curSpec.Tokens.StatusDone.Alpha(0.14)),
												s.BorderWidth(0),
											)
										}
										return s.Of(
											s.Background(curSpec.Tokens.SecondaryBtnBg),
											s.BorderWidth(0),
											s.Hover(s.Background(curSpec.Tokens.SecondaryBtnHover)),
											s.Pressed(s.Background(curSpec.Tokens.SecondaryBtnActive)),
										)
									}),
								)
							rawCopyBtn.OnClick(func() {
								if txt := formatActivityDetailCopyText(app.msgs(), item); txt != "" {
									app.writeClipboardText(txt)
									app.markCopiedFeedback(rawCopyTarget)
								}
							})
							rawCopyBtn.Children(func() {
								ui.Text(rawCopyLabelFn).Style(
									s.FontSize(chatBadgeFontSize),
									s.FontWeight(s.Bold),
									s.SingleLine(true),
									s.Dynamic(func() s.Attr {
										app.themeRev.Get()
										if rawCopiedFn() {
											return s.TextColor(app.currentTheme().Tokens.StatusDone)
										}
										return s.Of(
											s.TextColor(s.Palette.TextMuted),
											s.GroupHover(s.TextColor(s.Palette.Text)),
											s.GroupPressed(s.TextColor(s.Palette.Text)),
										)
									}),
								)
							})
						})

						if inputText := strings.TrimSpace(item.InputText); inputText != "" {
							ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
								ui.Text(app.msgs().TimelineActivityDetailInput()).
									Style(s.FontSize(chatBadgeFontSize), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
								ui.ScrollView().Key(fmt.Sprintf("collab-raw-in-%d-%s", msgID, item.ID)).
									Style(
										s.Width(s.Fill),
										s.MaxHeight(140),
										s.Padding(Space1, SpaceTight),
										s.Radius(RadiusSM),
										tonalWell,
									).
									Children(func() {
										ui.Text(inputText).
											Selectable().
											Style(s.Font(platformCodeFont()), s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.Text))
									})
							})
						}

						if output := strings.TrimSpace(item.Output); output != "" {
							preview, truncated, shownChars := truncateActivityOutput(output, activityOutputPreviewMaxRunes)
							ui.Column().Style(s.Width(s.Fill), s.Gap(SpaceHair)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Gap(Space1), s.Align(s.Center), s.Wrap(true)).Children(func() {
									ui.Text(app.msgs().TimelineActivityDetailOutput()).
										Style(s.FontSize(chatBadgeFontSize), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
									if truncated {
										ui.Text(app.msgs().TimelineActivityOutputTruncated(shownChars)).
											Style(s.FontSize(chatBadgeFontSize), s.TextColor(s.Palette.TextMuted))
									}
								})
								ui.ScrollView().Key(fmt.Sprintf("collab-raw-out-%d-%s", msgID, item.ID)).
									Style(
										s.Width(s.Fill),
										s.MaxHeight(140),
										s.Padding(Space1, SpaceTight),
										s.Radius(RadiusSM),
										tonalWell,
									).
									Children(func() {
										ui.Text(preview).
											Selectable().
											Style(s.Font(platformCodeFont()), s.FontSize(chatDetailFontSize), s.TextColor(s.Palette.Text))
									})
							})
						}

						if onCollapseDrawer != nil {
							app.renderExpandedCardCollapseFooter(collapseKey+"-raw", true, onCollapseDrawer)
						}
					})
			})
		})
}

// -----------------------------------------------------------------------------
// Tools-Expanded Mode: Wide Colleague Card + Unlinked Follow-Up Note Drawer
// -----------------------------------------------------------------------------

func (app *App) renderExpandedSubagentEntry(msg *timelineMessage, foldKey string, idx int, item client.ActivityItem) {
	detailKey := activityDetailKey(foldKey, item.ID)

	ui.Column().Key(fmt.Sprintf("tc-sub-wrap-%d-%d-%s", msg.ID, idx, item.ID)).
		Style(s.Width(s.Fill), s.Gap(Space1)).
		Children(func() {
			app.renderColleagueCard(msg, foldKey, item.ID, []string{item.ID}, idx, true)

			type expDrawerKey struct {
				open       bool
				turnActive bool
				phase      string
				live       bool
				bgWaiting  bool
				dataSig    string
				themeRev   uint64
			}
			ui.DynamicOn(func() expDrawerKey {
				app.timelineRev.Get()
				tRev := app.themeRev.Get()
				open := app.isActivityItemExpanded(detailKey)
				if !open {
					return expDrawerKey{themeRev: tRev}
				}
				sa, _, _, ok := resolveMessageSubagentByID(msg, item.ID)
				if !ok || !activityItemHasDetails(sa) {
					return expDrawerKey{themeRev: tRev}
				}
				turnActive := msg != nil && !msg.Done
				live := isSubagentLive(sa, turnActive)
				bgWaiting := !live && app.isSubagentBgWaiting(msg, sa)
				return expDrawerKey{
					open:       true,
					turnActive: turnActive,
					phase:      resolveSubagentPhase(sa),
					live:       live,
					bgWaiting:  bgWaiting,
					dataSig:    colleagueLedgerDataSignature(sa),
					themeRev:   tRev,
				}
			}, func(k expDrawerKey) {
				if !k.open {
					return
				}
				sa, absIdx, allSubs, ok := resolveMessageSubagentByID(msg, item.ID)
				if !ok {
					return
				}
				app.renderColleagueLedgerDrawer(msg, foldKey, absIdx, sa, colleagueTypeCounts(allSubs), 0.50)
			})
		})
}

func (app *App) renderUnlinkedFollowUpDrawer(msg *timelineMessage, foldKey string, idx int, item client.ActivityItem) {
	c := ui.Current()
	spec := app.currentTheme()
	m := app.msgs()
	col := item.Collab
	detailKey := activityDetailKey(foldKey, item.ID)
	collapseFollowUp := func() {
		if app.activityItemExpanded == nil {
			return
		}
		if app.activityItemExpanded[detailKey] {
			app.activityItemExpanded[detailKey] = false
			app.notifyTimeline()
		}
	}
	if col == nil {
		app.renderActivityDetailDrawer(spec, msg.ID, fmt.Sprintf("%d:%s", idx, item.ID), item, collapseFollowUp)
		return
	}
	leadCol := spec.UI.Accent
	if !leadCol.IsSet() {
		leadCol = s.Palette.Accent
	}
	rawKey := detailKey + "|raw"
	copyTarget := fmt.Sprintf("collab-fu-copy-%d-%d", msg.ID, idx)
	isCopiedFn := func() bool {
		app.overlayRev.Get()
		return app.pairCopyTarget == copyTarget && c.Now().Before(app.pairCopyUntil)
	}
	copyLabelFn := func() string {
		app.themeRev.Get()
		if isCopiedFn() {
			return app.msgs().TimelineActivityCopiedDetail()
		}
		return app.msgs().CollabCopyTranscript()
	}

	verb := m.CollabVerbFollowup()
	if rec := strings.TrimSpace(col.Recipient); rec != "" {
		verb = verb + " → " + rec
	}
	bodyText := strings.TrimSpace(col.Brief)
	if bodyText == "" {
		bodyText = strings.TrimSpace(col.Summary)
	}
	handoffText := strings.TrimSpace(col.Handoff)

	ui.Column().Key(fmt.Sprintf("tc-fu-detail-%d-%d", msg.ID, idx)).
		Style(
			s.Width(s.Fill),
			s.Margin(0, 0, SpaceHair, Space4),
			s.Radius(RadiusMD),
			s.Overflow(s.Clip),
			transitionDisclosureBody().attr(),
			s.Background(spec.Tokens.TrayBg),
			s.BorderWidth(1),
			s.BorderColor(spec.Tokens.HairlineBorder),
		).
		Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(Space2, Space3), s.Gap(SpaceTight)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(SpaceTight), s.Align(s.Center)).Children(func() {
					app.renderSmallMonogramBadge(m.CollabLeadMonogram(), leadCol)
					ui.Text(m.CollabLeadName()).
						Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.FontWeight(s.Semibold), s.SingleLine(true), s.NoShrink(true), s.TextColor(s.Palette.Text))
					ui.Text(verb).
						Style(s.Font(platformChatFont()), s.FontSize(chatDetailFontSize), s.SingleLine(true), s.MinWidth(0), s.Grow(1), s.TextColor(s.Palette.TextMuted)).
						TruncateMiddle()
					copyBtn := ui.ButtonBase().Key(fmt.Sprintf("btn-fu-copy-%d-%d", msg.ID, idx)).
						Role(ui.RoleButton).
						Label(copyLabelFn).
						KeepFocus().
						TabStop(false).
						Style(
							s.NoShrink(true),
							s.Padding(SpaceHair, SpaceTight),
							s.Radius(RadiusSM),
							s.Cursor(s.CursorPointer),
							s.Background(spec.Tokens.SecondaryBtnBg),
							s.BorderWidth(0),
							s.Hover(s.Background(spec.Tokens.SecondaryBtnHover)),
							s.Pressed(s.Background(spec.Tokens.SecondaryBtnActive)),
						)
					copyBtn.OnClick(func() {
						txt := m.CollabLeadName() + " " + verb + ":\n" + bodyText
						if handoffText != "" {
							txt += "\n\n" + handoffText
						}
						app.writeClipboardText(strings.TrimSpace(txt))
						app.markCopiedFeedback(copyTarget)
					})
					copyBtn.Children(func() {
						ui.Text(copyLabelFn).Style(s.Font(platformChatFont()), s.FontSize(chatBadgeFontSize), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
					})
				})

				if bodyText != "" {
					app.renderCollabProse(spec, bodyText, false)
				}
				if handoffText != "" {
					ui.Box().Style(s.Width(s.Fill), s.Padding(Space1, Space2), s.Radius(RadiusSM), s.Background(spec.Tokens.CardBg), s.BorderWidth(0)).Children(func() {
						app.renderCollabProse(spec, handoffText, true)
					})
				}
			})

			app.renderCollabRawFooter(spec, msg.ID, idx, item, rawKey, fmt.Sprintf("btn-collab-fu-collapse-%d-%d", msg.ID, idx), collapseFollowUp)
		})
}
