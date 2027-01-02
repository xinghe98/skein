package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// mobileRecentFullActivityItems is the number of most recent ActivitySummary items
	// per session that keep full 2,400-rune output previews on the mobile JSON wire.
	// Older historical items beyond this window are condensed to mobileHistoricalOutputMaxRunes
	// so long-running sessions with hundreds of read_file calls stay compact on 256 MiB ART heaps.
	mobileRecentFullActivityItems  = 60
	mobileHistoricalOutputMaxRunes = 512
	mobileHistoricalInputMaxRunes  = 512

	// mobileInlineDiffPatchMaxBytes and mobileInlineDiffPatchTotalBudgetBytes keep large
	// unified patches (up to 2 MiB per worktree) out of every routine SnapshotJSON payload
	// when per-file diff stats (`Files`) are already present. Mobile Review panes lazily
	// fetch full patches on demand via DiffWorktreeJSON.
	mobileInlineDiffPatchMaxBytes         = 64 * 1024
	mobileInlineDiffPatchTotalBudgetBytes = 256 * 1024

	mobileHistoricalCollabBriefMaxRunes    = 1200
	mobileHistoricalCollabHandoffMaxRunes  = 800
	mobileHistoricalCollabFollowUpMaxRunes = 280
	mobileHistoricalCollabUpdateMaxRunes   = 200
	mobileHistoricalCollabSubTaskMaxRunes  = 200
	mobileCoveredWorkLogSummaryMaxRunes    = 200

	// mobileRecentFullThoughtBlocks is the number of most recent ThoughtBlock entries per
	// session that retain a generous preview budget on the mobile JSON wire. Older completed
	// thought blocks beyond this window are condensed to mobileHistoricalThoughtMaxRunes so
	// multi-hour reasoning traces cannot inflate SnapshotJSON across JNI/ObjC heaps.
	mobileRecentFullThoughtBlocks   = 8
	mobileRecentThoughtMaxRunes     = 4096
	mobileActiveThoughtMaxRunes     = 16384
	mobileHistoricalThoughtMaxRunes = 800

	maxProjectedCollabToolInputBytes = 24 * 1024
)

// CompactSnapshotForMobile returns a mobile-wire-optimized view of snap that eliminates
// multi-megabyte structural duplications before JNI / JSON transfer without losing
// user-visible fidelity:
//
//  1. Worktree Diff deduplication: omits session-keyed Diffs[sid] copies whenever
//     Diffs[worktree_id] already carries the exact same worktree diff (mobile resolves
//     diffs[sess.worktreeId] first and falls back to diffs[sessionId]).
//  2. ToolCall <-> ActivitySummary deduplication: when ActivitySummary already carries
//     an item for (ToolCallID, TurnID), clears duplicate Output and Input from ToolCalls[i]
//     while preserving all ordering, status, timing, location, and diff-stat metadata.
//  3. Historical activity condensation: keeps full 2,400-rune previews on the latest 60
//     activity items per session and condenses older historical items to 512-rune previews.
//  4. Attachment binary guard: strips any residual base64 data-URI Content from
//     timeline/optimistic/queued attachments (preserving kind, path, line ranges, and
//     session-mention titles).
func CompactSnapshotForMobile(snap StateSnapshot) StateSnapshot {
	out := snap
	// Mobile fetches workspace file lists on demand via ListWorktreeFilesJSON and
	// maintains an LRU cache in SkeinAppViewModel rather than receiving megabytes
	// of repeated file lists on every SnapshotJSON transfer.
	out.WorktreeFiles = nil

	nonGitProjects := make(map[string]struct{})
	for _, p := range snap.Projects {
		if !p.IsGit() && strings.TrimSpace(p.ID) != "" {
			nonGitProjects[p.ID] = struct{}{}
		}
	}
	var nonGitSessions map[string]struct{}
	var nonGitWorktrees map[string]struct{}
	if len(nonGitProjects) > 0 {
		nonGitSessions = make(map[string]struct{})
		nonGitWorktrees = make(map[string]struct{})
		if len(snap.Worktrees) > 0 {
			cleanWTs := make(map[string][]protocol.WorktreeInfo, len(snap.Worktrees))
			for pid, list := range snap.Worktrees {
				if _, isFolder := nonGitProjects[pid]; !isFolder {
					cleanWTs[pid] = list
					continue
				}
				cp := make([]protocol.WorktreeInfo, len(list))
				for i, wt := range list {
					if wtID := strings.TrimSpace(wt.ID); wtID != "" {
						nonGitWorktrees[wtID] = struct{}{}
					}
					wt.Branch = ""
					wt.BaseBranch = ""
					wt.HeadCommit = ""
					wt.Additions = 0
					wt.Deletions = 0
					wt.ChangedFiles = 0
					wt.Dirty = false
					cp[i] = wt
				}
				cleanWTs[pid] = cp
			}
			out.Worktrees = cleanWTs
		}
		if len(snap.Branches) > 0 {
			cleanBranches := make(map[string][]protocol.BranchRef, len(snap.Branches))
			for pid, list := range snap.Branches {
				if _, isFolder := nonGitProjects[pid]; isFolder {
					continue
				}
				cleanBranches[pid] = list
			}
			out.Branches = cleanBranches
		}
		if len(snap.Sessions) > 0 {
			cleanSessions := make(map[string]protocol.Session, len(snap.Sessions))
			for sid, sess := range snap.Sessions {
				if _, isFolder := nonGitProjects[sess.ProjectID]; !isFolder {
					cleanSessions[sid] = sess
					continue
				}
				nonGitSessions[sid] = struct{}{}
				if wtID := strings.TrimSpace(sess.WorktreeID); wtID != "" {
					nonGitWorktrees[wtID] = struct{}{}
				}
				sess.Additions = 0
				sess.Deletions = 0
				if sess.SourceContext != nil {
					cpCtx := *sess.SourceContext
					cpCtx.Branch = ""
					cpCtx.HeadSHA = ""
					sess.SourceContext = &cpCtx
				}
				cleanSessions[sid] = sess
			}
			out.Sessions = cleanSessions
		}
		if len(snap.PeerPresences) > 0 {
			cleanPres := make(map[string]protocol.PeerPresence, len(snap.PeerPresences))
			for sid, pres := range snap.PeerPresences {
				_, folderByProj := nonGitProjects[pres.ProjectID]
				_, folderBySess := nonGitSessions[sid]
				if folderByProj || folderBySess {
					pres.Branch = ""
				}
				cleanPres[sid] = pres
			}
			out.PeerPresences = cleanPres
		}
		if len(snap.PeerOverlaps) > 0 {
			cleanOverlaps := make(map[string][]protocol.FileOverlap, len(snap.PeerOverlaps))
			for pid, list := range snap.PeerOverlaps {
				if _, isFolder := nonGitProjects[pid]; !isFolder {
					cleanOverlaps[pid] = list
					continue
				}
				cp := make([]protocol.FileOverlap, len(list))
				for i, ov := range list {
					ov.Branches = nil
					cp[i] = ov
				}
				cleanOverlaps[pid] = cp
			}
			out.PeerOverlaps = cleanOverlaps
		}
	}

	// 1. Deduplicate worktree-scoped diffs (N+1 copies -> 1 copy per unique worktree)
	// and omit oversized inline patches so session-completion bursts do not ship
	// multi-megabyte patches on every SnapshotJSON. Non-Git folder workspaces omit
	// diff payloads entirely.
	if len(snap.Diffs) > 0 {
		dedupDiffs := make(map[string]protocol.DiffUpdatedPayload, len(snap.Diffs))
		type patchCandidate struct {
			key  string
			size int
		}
		var inlineCandidates []patchCandidate
		for key, d := range snap.Diffs {
			wtID := strings.TrimSpace(d.WorktreeID)
			if len(nonGitProjects) > 0 {
				if _, skipSess := nonGitSessions[key]; skipSess {
					continue
				}
				if _, skipWTKey := nonGitWorktrees[key]; skipWTKey {
					continue
				}
				if wtID != "" {
					if _, skipWT := nonGitWorktrees[wtID]; skipWT {
						continue
					}
				}
			}
			if wtID != "" && key != wtID {
				if wtDiff, ok := snap.Diffs[wtID]; ok &&
					wtDiff.Patch == d.Patch &&
					wtDiff.TotalAdditions == d.TotalAdditions &&
					wtDiff.TotalDeletions == d.TotalDeletions {
					continue
				}
			}
			if len(d.Files) > 0 && len(d.Patch) > mobileInlineDiffPatchMaxBytes {
				d.Patch = ""
			} else if len(d.Files) == 0 && len(d.Patch) > mobileInlineDiffPatchTotalBudgetBytes {
				d.Patch = ""
			} else if len(d.Files) > 0 && len(d.Patch) > 0 {
				inlineCandidates = append(inlineCandidates, patchCandidate{key: key, size: len(d.Patch)})
			}
			dedupDiffs[key] = d
		}
		if len(inlineCandidates) > 1 {
			sort.Slice(inlineCandidates, func(i, j int) bool {
				if inlineCandidates[i].size != inlineCandidates[j].size {
					return inlineCandidates[i].size < inlineCandidates[j].size
				}
				return inlineCandidates[i].key < inlineCandidates[j].key
			})
			usedBytes := 0
			for _, cand := range inlineCandidates {
				if usedBytes+cand.size > mobileInlineDiffPatchTotalBudgetBytes {
					d := dedupDiffs[cand.key]
					d.Patch = ""
					dedupDiffs[cand.key] = d
					continue
				}
				usedBytes += cand.size
			}
		}
		out.Diffs = dedupDiffs
	}

	// 2. Compact timelines (deduplicate ToolCalls vs ActivitySummary + condense old history).
	if len(snap.Timelines) > 0 {
		compactedTimelines := make(map[string]*SessionTimeline, len(snap.Timelines))
		for sid, tl := range snap.Timelines {
			if tl == nil {
				continue
			}
			compactedTimelines[sid] = compactTimelineForMobile(tl)
		}
		out.Timelines = compactedTimelines
	}

	return out
}

func compactTimelineForMobile(tl *SessionTimeline) *SessionTimeline {
	cp := *tl

	if len(tl.Messages) > 0 && timelineMessagesNeedSanitize(tl.Messages) {
		msgs := make([]TimelineMessage, len(tl.Messages))
		for i, m := range tl.Messages {
			m.Attachments = sanitizeProjectedAttachments(m.Attachments)
			msgs[i] = m
		}
		cp.Messages = msgs
	}
	if len(tl.Optimistic) > 0 {
		opts := make([]OptimisticMessage, len(tl.Optimistic))
		for i, opt := range tl.Optimistic {
			opt.Attachments = sanitizeProjectedAttachments(opt.Attachments)
			opts[i] = opt
		}
		cp.Optimistic = opts
	}
	if len(tl.QueuedTurns) > 0 {
		qts := make([]QueuedTurn, len(tl.QueuedTurns))
		for i, q := range tl.QueuedTurns {
			q.Attachments = sanitizeProjectedAttachments(q.Attachments)
			qts[i] = q
		}
		cp.QueuedTurns = qts
	}

	if len(tl.Thoughts) > 0 {
		cutoff := len(tl.Thoughts) - mobileRecentFullThoughtBlocks
		if cutoff < 0 {
			cutoff = 0
		}
		var compactedThoughts []ThoughtBlock
		for i, th := range tl.Thoughts {
			maxRunes := mobileRecentThoughtMaxRunes
			if !th.Completed {
				maxRunes = mobileActiveThoughtMaxRunes
			} else if i < cutoff {
				maxRunes = mobileHistoricalThoughtMaxRunes
			}
			if th.Content != "" && utf8.RuneCountInString(th.Content) > maxRunes {
				if compactedThoughts == nil {
					compactedThoughts = make([]ThoughtBlock, len(tl.Thoughts))
					copy(compactedThoughts, tl.Thoughts)
				}
				compactedThoughts[i].Content = truncateMarkdownSafeRunes(strings.TrimRight(th.Content, "\r\n"), maxRunes)
			}
		}
		if compactedThoughts != nil {
			cp.Thoughts = compactedThoughts
		}
	}

	var coveredByTurnID map[string]bool // "turnID\x00itemID" -> true
	var coveredUnkeyed map[string]bool  // itemID -> true
	if tl.ActivitySummary != nil && len(tl.ActivitySummary.Items) > 0 {
		sumCopy := *tl.ActivitySummary
		items := make([]ActivityItem, len(tl.ActivitySummary.Items))
		coveredByTurnID = make(map[string]bool, len(tl.ActivitySummary.Items))
		coveredUnkeyed = make(map[string]bool)
		cutoff := len(tl.ActivitySummary.Items) - mobileRecentFullActivityItems
		if cutoff < 0 {
			cutoff = 0
		}
		for i, it := range tl.ActivitySummary.Items {
			id := strings.TrimSpace(it.ID)
			if id != "" {
				tid := strings.TrimSpace(it.TurnID)
				if tid != "" {
					coveredByTurnID[tid+"\x00"+id] = true
				} else {
					coveredUnkeyed[id] = true
				}
			}
			if i < cutoff {
				if it.Output != "" {
					it.Output = truncateMarkdownSafeRunes(strings.TrimRight(it.Output, "\r\n"), mobileHistoricalOutputMaxRunes)
				}
				if it.InputText != "" {
					it.InputText = FormatOutputPreview(it.InputText, mobileHistoricalInputMaxRunes)
				}
				if it.Collab != nil {
					it.Collab = compactHistoricalCollabForMobile(it.Collab)
				}
			} else {
				if it.Output != "" {
					it.Output = truncateMarkdownSafeRunes(strings.TrimRight(it.Output, "\r\n"), defaultOutputPreviewMaxRunes)
				}
				if it.Collab != nil {
					it.Collab = cloneSubagentCollab(it.Collab)
				}
			}
			items[i] = it
		}
		sumCopy.Items = items
		cp.ActivitySummary = &sumCopy
	}

	if len(tl.ToolCalls) > 0 && (len(coveredByTurnID) > 0 || len(coveredUnkeyed) > 0) {
		tcs := make([]ToolCallState, len(tl.ToolCalls))
		for i, tc := range tl.ToolCalls {
			id := strings.TrimSpace(tc.ToolCallID)
			tcTurn := strings.TrimSpace(tc.TurnID)
			covered := false
			if tcTurn != "" {
				covered = coveredByTurnID[tcTurn+"\x00"+id] || coveredUnkeyed[id]
			} else if id != "" {
				covered = coveredUnkeyed[id]
				if !covered {
					for k := range coveredByTurnID {
						if strings.HasSuffix(k, "\x00"+id) {
							covered = true
							break
						}
					}
				}
			}
			if covered {
				tc.Output = ""
				tc.Input = nil
			}
			tcs[i] = tc
		}
		cp.ToolCalls = tcs
	}

	if len(tl.WorkLog) > 0 && (len(coveredByTurnID) > 0 || len(coveredUnkeyed) > 0) {
		wls := make([]protocol.WorkLogPayload, len(tl.WorkLog))
		for i, wl := range tl.WorkLog {
			id := strings.TrimSpace(wl.EntryID)
			if id == "" {
				id = fmt.Sprintf("wl-%d", i)
			}
			wlTurn := strings.TrimSpace(wl.TurnID)
			covered := false
			if wlTurn != "" {
				covered = coveredByTurnID[wlTurn+"\x00"+id] || coveredUnkeyed[id]
			} else if id != "" {
				covered = coveredUnkeyed[id]
				if !covered {
					for k := range coveredByTurnID {
						if strings.HasSuffix(k, "\x00"+id) {
							covered = true
							break
						}
					}
				}
			}
			if covered {
				if wl.Summary != "" && utf8.RuneCountInString(wl.Summary) > mobileCoveredWorkLogSummaryMaxRunes {
					wl.Summary = truncateMarkdownSafeRunes(strings.TrimRight(wl.Summary, "\r\n"), mobileCoveredWorkLogSummaryMaxRunes)
				}
				if wl.Subagent != nil {
					subCopy := cloneSubagentRunMeta(wl.Subagent)
					subCopy.Prompt = ""
					subCopy.FinalReply = ""
					wl.Subagent = subCopy
				}
			}
			wls[i] = wl
		}
		cp.WorkLog = wls
	}

	return &cp
}

const (
	toolOutputOmittedPrefix = "\n… (+"
	toolOutputOmittedSuffix = " chars omitted) …\n"
)

func parseBoundedToolOutput(s string) (head, tail string, omitted int, ok bool) {
	pIdx := strings.Index(s, toolOutputOmittedPrefix)
	if pIdx < 0 {
		return "", "", 0, false
	}
	numStart := pIdx + len(toolOutputOmittedPrefix)
	sIdx := strings.Index(s[numStart:], toolOutputOmittedSuffix)
	if sIdx <= 0 {
		return "", "", 0, false
	}
	numStr := s[numStart : numStart+sIdx]
	n := 0
	for i := 0; i < len(numStr); i++ {
		ch := numStr[i]
		if ch < '0' || ch > '9' {
			return "", "", 0, false
		}
		n = n*10 + int(ch-'0')
	}
	if n <= 0 {
		return "", "", 0, false
	}
	return s[:pIdx], s[numStart+sIdx+len(toolOutputOmittedSuffix):], n, true
}

func appendBoundedToolOutput(existing, delta string, maxRunes int) string {
	if delta == "" {
		return existing
	}
	if maxRunes <= 0 {
		return existing + delta
	}
	headBudget := maxRunes / 2
	tailBudget := maxRunes - headBudget
	existingRunes := utf8.RuneCountInString(existing)

	if existingRunes > maxRunes {
		if head, tail, prevOmitted, hasMarker := parseBoundedToolOutput(existing); hasMarker {
			headRunes := utf8.RuneCountInString(head)
			if headRunes <= headBudget {
				availTail := maxRunes - headRunes
				if availTail < 1 {
					availTail = 1
				}
				tailPool := []rune(tail + delta)
				dropped := 0
				if len(tailPool) > availTail {
					dropped = len(tailPool) - availTail
					tailPool = tailPool[dropped:]
				}
				newOmitted := prevOmitted + dropped
				return fmt.Sprintf("%s%s%d%s%s", head, toolOutputOmittedPrefix, newOmitted, toolOutputOmittedSuffix, string(tailPool))
			}
		}
	}

	deltaRunes := utf8.RuneCountInString(delta)
	if existingRunes+deltaRunes <= maxRunes {
		return existing + delta
	}

	combined := []rune(existing + delta)
	omitted := len(combined) - headBudget - tailBudget
	if omitted <= 0 {
		return string(combined)
	}
	head := string(combined[:headBudget])
	tail := string(combined[len(combined)-tailBudget:])
	return fmt.Sprintf("%s%s%d%s%s", head, toolOutputOmittedPrefix, omitted, toolOutputOmittedSuffix, tail)
}

// truncateMarkdownSafeRunes slices text to at most maxRunes valid UTF-8 runes,
// preferring clean line/word boundaries, closing any unclosed fenced code block
// (``` or ~~~) opened before the cut, dropping broken trailing markdown link/image
// openers ([...(, ![...) or partial table delimiter lines, and appending `…`.
func truncateMarkdownSafeRunes(text string, maxRunes int) string {
	if maxRunes <= 0 || text == "" {
		return ""
	}
	if len(text) <= maxRunes || utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	runes := []rune(text)
	if maxRunes == 1 {
		return "…"
	}

	limit := maxRunes - 1
	inFence, fenceChar, fenceLen := scanUnclosedMarkdownFence(string(runes[:limit]))
	if inFence {
		closingLen := 1 + fenceLen + 2 // "\n" + fence + "\n…"
		if maxRunes > closingLen+2 {
			limit = maxRunes - closingLen
			inFence, fenceChar, fenceLen = scanUnclosedMarkdownFence(string(runes[:limit]))
		}
	}

	cut := chooseMarkdownCutBoundary(runes, limit, inFence)
	candidate := string(runes[:cut])
	inFence, fenceChar, fenceLen = scanUnclosedMarkdownFence(candidate)
	candidate = stripBrokenTrailingMarkdown(candidate, inFence)
	inFence, fenceChar, fenceLen = scanUnclosedMarkdownFence(candidate)
	candidate = strings.TrimRight(candidate, " \t\r\n")

	if candidate == "" {
		fallback := strings.TrimRight(string(runes[:maxRunes-1]), " \t\r\n")
		if fallback == "" {
			return "…"
		}
		return fallback + "…"
	}

	if inFence {
		closing := "\n" + strings.Repeat(string(fenceChar), fenceLen) + "\n…"
		closingRunes := utf8.RuneCountInString(closing)
		if utf8.RuneCountInString(candidate)+closingRunes > maxRunes {
			avail := maxRunes - closingRunes
			if avail <= 0 {
				return strings.TrimRight(string(runes[:maxRunes-1]), " \t\r\n") + "…"
			}
			candRunes := []rune(candidate)
			if len(candRunes) > avail {
				candidate = strings.TrimRight(string(candRunes[:avail]), " \t\r\n")
			}
			inFence, fenceChar, fenceLen = scanUnclosedMarkdownFence(candidate)
			if !inFence {
				if candidate == "" {
					return strings.TrimRight(string(runes[:maxRunes-1]), " \t\r\n") + "…"
				}
				return candidate + "…"
			}
			closing = "\n" + strings.Repeat(string(fenceChar), fenceLen) + "\n…"
		}
		if candidate == "" {
			return strings.TrimRight(string(runes[:maxRunes-1]), " \t\r\n") + "…"
		}
		return candidate + closing
	}

	return candidate + "…"
}

func chooseMarkdownCutBoundary(runes []rune, limit int, preferLineOnly bool) int {
	if limit <= 0 || limit >= len(runes) {
		return limit
	}
	minKeep := (limit * 4) / 5
	if minKeep < 1 {
		minKeep = 1
	}
	for i := limit; i >= minKeep; i-- {
		if i < len(runes) && runes[i] == '\n' {
			return i
		}
	}
	if !preferLineOnly {
		for i := limit; i >= minKeep; i-- {
			if i < len(runes) && (runes[i] == ' ' || runes[i] == '\t') {
				return i
			}
		}
	}
	return limit
}

func trimUpTo3LeadingSpaces(line string) string {
	n := 0
	for n < len(line) && n < 3 && line[n] == ' ' {
		n++
	}
	return line[n:]
}

func parseMarkdownFenceOpener(line string) (fenceChar rune, fenceLen int, ok bool) {
	trimmed := trimUpTo3LeadingSpaces(strings.TrimRight(line, "\r"))
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.ContainsRune(trimmed[n:], '`') {
		return 0, 0, false
	}
	return rune(ch), n, true
}

func isMarkdownFenceCloser(line string, fenceChar rune, fenceLen int) bool {
	trimmed := trimUpTo3LeadingSpaces(strings.TrimRight(line, " \t\r"))
	if len(trimmed) < fenceLen {
		return false
	}
	n := 0
	for n < len(trimmed) && rune(trimmed[n]) == fenceChar {
		n++
	}
	return n >= fenceLen && n == len(trimmed)
}

func scanUnclosedMarkdownFence(s string) (inFence bool, fenceChar rune, fenceLen int) {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for _, line := range lines {
		if !inFence {
			if ch, n, ok := parseMarkdownFenceOpener(line); ok {
				inFence = true
				fenceChar = ch
				fenceLen = n
			}
		} else if isMarkdownFenceCloser(line, fenceChar, fenceLen) {
			inFence = false
			fenceChar = 0
			fenceLen = 0
		}
	}
	return inFence, fenceChar, fenceLen
}

func isPartialTableDelimiterLine(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" || !strings.ContainsRune(t, '|') {
		return false
	}
	hasSep := false
	for _, r := range t {
		switch r {
		case '-', ':':
			hasSep = true
		case '|', ' ', '\t':
		default:
			return false
		}
	}
	return hasSep
}

func stripBrokenTrailingMarkdown(s string, inFence bool) string {
	s = strings.TrimRight(s, " \t\r\n")
	if s == "" {
		return ""
	}
	lastNL := strings.LastIndexByte(s, '\n')
	lineStart := 0
	if lastNL >= 0 {
		lineStart = lastNL + 1
	}
	lastLine := s[lineStart:]

	// Drop a trailing bare opening fence line with no content lines beneath it.
	if _, _, isOpener := parseMarkdownFenceOpener(lastLine); isOpener {
		return strings.TrimRight(s[:lineStart], " \t\r\n")
	}

	if inFence {
		return s
	}

	// Drop trailing partial/dangling markdown table delimiter row (e.g. "| --- | :--").
	if isPartialTableDelimiterLine(lastLine) && lineStart > 0 {
		return strings.TrimRight(s[:lineStart], " \t\r\n")
	}

	// Drop a broken trailing markdown link/image opener `[...(` or `![...` on the last line.
	if idx := strings.LastIndex(lastLine, "]("); idx >= 0 && !strings.ContainsRune(lastLine[idx+2:], ')') {
		openIdx := strings.LastIndexByte(lastLine[:idx], '[')
		if openIdx >= 0 {
			if openIdx > 0 && lastLine[openIdx-1] == '!' {
				openIdx--
			}
			if lineStart+openIdx > 0 {
				return strings.TrimRight(s[:lineStart+openIdx], " \t\r\n")
			}
		}
	}
	if openIdx := strings.LastIndexByte(lastLine, '['); openIdx >= 0 && !strings.ContainsRune(lastLine[openIdx+1:], ']') {
		if openIdx > 0 && lastLine[openIdx-1] == '!' {
			openIdx--
		}
		if lineStart+openIdx > 0 {
			return strings.TrimRight(s[:lineStart+openIdx], " \t\r\n")
		}
	}

	return s
}

func compactHistoricalCollabForMobile(in *SubagentCollab) *SubagentCollab {
	if in == nil {
		return nil
	}
	cp := cloneSubagentCollab(in)

	for i := range cp.FollowUps {
		if utf8.RuneCountInString(cp.FollowUps[i].Text) > mobileHistoricalCollabFollowUpMaxRunes {
			cp.FollowUps[i].Text = truncateCollabRunes(cp.FollowUps[i].Text, mobileHistoricalCollabFollowUpMaxRunes)
		}
	}
	for i := range cp.Updates {
		if utf8.RuneCountInString(cp.Updates[i].Text) > mobileHistoricalCollabUpdateMaxRunes {
			cp.Updates[i].Text = truncateCollabRunes(cp.Updates[i].Text, mobileHistoricalCollabUpdateMaxRunes)
		}
	}
	for i := range cp.SubTasks {
		if utf8.RuneCountInString(cp.SubTasks[i].Task) > mobileHistoricalCollabSubTaskMaxRunes {
			cp.SubTasks[i].Task = truncateCollabRunes(cp.SubTasks[i].Task, mobileHistoricalCollabSubTaskMaxRunes)
		}
	}
	if cp.Handoff != "" && utf8.RuneCountInString(cp.Handoff) > mobileHistoricalCollabHandoffMaxRunes {
		cp.Handoff = truncateCollabRunes(cp.Handoff, mobileHistoricalCollabHandoffMaxRunes)
	}

	trimmedBrief := trimBriefSectionsToMaxRunes(cp.BriefSections, mobileHistoricalCollabBriefMaxRunes)

	if cp.Brief != "" && utf8.RuneCountInString(cp.Brief) > mobileHistoricalCollabBriefMaxRunes {
		cp.Brief = truncateCollabRunes(cp.Brief, mobileHistoricalCollabBriefMaxRunes)
		trimmedBrief = true
	}
	if trimmedBrief {
		cp.BriefTruncated = true
		if cp.BriefOriginalBytes == 0 && len(in.Brief) > 0 {
			cp.BriefOriginalBytes = len(in.Brief)
		}
	}
	return cp
}

var (
	projectedCollabPriorityKeys = []string{
		"command", "cmd", "CommandLine", "command_line", "script",
		"path", "Path", "file_path", "filePath", "TargetFile", "cwd",
		"query", "Query", "pattern", "regex", "search",
		"Role", "role", "TypeName", "type_name", "agent_type", "subagent_type",
		"Model", "model", "Workspace", "workspace", "isolation",
		"Recipient", "recipient", "to", "agent_id",
		"description", "Description", "name", "Title", "title",
		"StartLine", "EndLine", "start_line", "end_line",
	}
	projectedCollabNarrativeKeys = []string{
		"Prompt", "prompt", "Message", "message", "instructions", "context", "task", "tasks",
	}
)

// boundProjectedToolInputFor applies tool-aware bounding for projected tool call
// inputs: subagent/collaboration tools retain up to 24 KiB with full metadata
// and remaining-budget narrative condensation (never stripping Prompt, Message,
// Model, Workspace, Recipient, tasks, or context), while regular tools stay at
// maxProjectedToolInputBytes (4 KiB).
func boundProjectedToolInputFor(name, kind string, raw json.RawMessage) json.RawMessage {
	if isCollabTool(name, kind) {
		return boundProjectedCollabInput(raw, maxProjectedCollabToolInputBytes)
	}
	return boundProjectedToolInput(raw, maxProjectedToolInputBytes)
}

func boundProjectedCollabInput(raw json.RawMessage, maxBytes int) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if maxBytes <= 0 || len(trimmed) <= maxBytes {
		return bytes.Clone(trimmed)
	}

	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil && len(obj) > 0 {
		narrativeSet := make(map[string]bool, len(projectedCollabNarrativeKeys))
		presentNarr := make([]string, 0, len(projectedCollabNarrativeKeys))
		for _, nk := range projectedCollabNarrativeKeys {
			narrativeSet[nk] = true
			if _, ok := obj[nk]; ok {
				presentNarr = append(presentNarr, nk)
			}
		}

		buildBase := func(includeOthers bool, priorityLimit int) map[string]any {
			out := make(map[string]any, len(obj)+2)
			kept := make(map[string]bool, len(projectedCollabPriorityKeys))
			for _, k := range projectedCollabPriorityKeys {
				if narrativeSet[k] {
					continue
				}
				if v, ok := obj[k]; ok {
					out[k] = condenseProjectedJSONValue(v, priorityLimit)
					kept[k] = true
				}
			}
			if includeOthers {
				for k, v := range obj {
					if kept[k] || narrativeSet[k] {
						continue
					}
					out[k] = condenseProjectedJSONValue(v, 256)
				}
			}
			out["_truncated"] = true
			out["_original_bytes"] = len(trimmed)
			return out
		}

		if len(presentNarr) > 0 {
			base := buildBase(true, 512)
			encodedOthers, err := json.Marshal(base)
			if err != nil || maxBytes-len(encodedOthers)-128 < 512 {
				base = buildBase(false, 512)
				encodedOthers, err = json.Marshal(base)
			}
			if err == nil && len(encodedOthers) < maxBytes-128 {
				if encoded := encodeProjectedWithNarrativeBudget(base, obj, presentNarr, len(encodedOthers), maxBytes); len(encoded) > 0 {
					return encoded
				}
			}
		}

		condensed := buildBase(true, 512)
		for _, nk := range presentNarr {
			condensed[nk] = condenseProjectedJSONValue(obj[nk], 256)
		}
		if encoded, err := json.Marshal(condensed); err == nil && len(encoded) <= maxBytes {
			return encoded
		}

		minimal := buildBase(false, 256)
		if encoded, err := json.Marshal(minimal); err == nil && len(encoded) <= maxBytes {
			return encoded
		}
	}

	preview := FormatOutputPreview(string(trimmed), min(maxBytes/2, 512))
	fallback, err := json.Marshal(map[string]any{
		"_truncated":      true,
		"_original_bytes": len(trimmed),
		"preview":         preview,
	})
	if err != nil {
		return nil
	}
	return fallback
}

func encodeProjectedWithNarrativeBudget(
	base map[string]any,
	obj map[string]any,
	presentNarr []string,
	encodedOthersLen int,
	maxBytes int,
) json.RawMessage {
	budget := maxBytes - encodedOthersLen - 128
	if budget <= 0 {
		return nil
	}
	rawSizes := make(map[string]int, len(presentNarr))
	for _, k := range presentNarr {
		if b, err := json.Marshal(obj[k]); err == nil {
			rawSizes[k] = len(b) + len(k) + 6
		}
	}
	for attempt := 0; attempt < 6 && budget > 32; attempt++ {
		cand := make(map[string]any, len(base)+len(presentNarr))
		for k, v := range base {
			cand[k] = v
		}
		rem := budget
		largeKeys := make([]string, 0, len(presentNarr))
		for _, k := range presentNarr {
			fair := rem / max(1, len(presentNarr))
			if sz := rawSizes[k]; sz > 0 && sz <= fair {
				cand[k] = obj[k]
				rem -= sz
			} else {
				largeKeys = append(largeKeys, k)
			}
		}
		if len(largeKeys) > 0 {
			perKey := (rem - len(largeKeys)*16) / len(largeKeys)
			if perKey < 48 {
				perKey = 48
			}
			for _, k := range largeKeys {
				cand[k] = condenseProjectedNarrativeValue(obj[k], max(32, perKey-len(k)-6))
			}
		}
		encoded, err := json.Marshal(cand)
		if err == nil && len(encoded) <= maxBytes {
			return encoded
		}
		if err != nil {
			return nil
		}
		overflow := len(encoded) - maxBytes
		narrActual := len(encoded) - encodedOthersLen
		narrTarget := maxBytes - encodedOthersLen - 64
		if narrTarget <= 32 {
			break
		}
		scaled := int(float64(budget)*float64(narrTarget)/float64(max(narrActual, 1))) - 32
		nextBudget := min(scaled, budget-overflow-32)
		if nextBudget >= budget {
			nextBudget = budget / 2
		}
		budget = nextBudget
	}
	return nil
}

func condenseProjectedNarrativeValue(v any, maxBytes int) any {
	if maxBytes <= 0 {
		return ""
	}
	switch x := v.(type) {
	case string:
		if len(x) <= maxBytes {
			return x
		}
		return truncateProjectedUTF8Bytes(x, max(0, maxBytes-len("…"))) + "…"
	case []any:
		if len(x) == 0 {
			return x
		}
		maxItems := min(len(x), 16)
		perItem := max(96, (maxBytes/max(1, maxItems))-24)
		out := make([]any, 0, maxItems+1)
		for _, item := range x[:maxItems] {
			out = append(out, condenseProjectedNarrativeItem(item, perItem))
		}
		if len(x) > maxItems {
			out = append(out, fmt.Sprintf("… (+%d items)", len(x)-maxItems))
		}
		return out
	default:
		return condenseProjectedJSONValue(v, maxBytes)
	}
}

func condenseProjectedNarrativeItem(v any, budget int) any {
	m, ok := v.(map[string]any)
	if !ok {
		return condenseProjectedNarrativeValue(v, budget)
	}
	out := make(map[string]any, len(m))
	metaBytes := 0
	var taskKeys []string
	for k, val := range m {
		switch strings.ToLower(k) {
		case "task", "prompt", "description", "instructions", "message", "context":
			taskKeys = append(taskKeys, k)
		default:
			cv := condenseProjectedJSONValue(val, 256)
			out[k] = cv
			if s, ok := cv.(string); ok {
				metaBytes += len(s) + len(k) + 6
			} else {
				metaBytes += len(k) + 16
			}
		}
	}
	rem := max(64, budget-metaBytes)
	perTask := max(48, rem/max(1, len(taskKeys)))
	for _, k := range taskKeys {
		out[k] = condenseProjectedNarrativeValue(m[k], perTask)
	}
	return out
}

func condenseProjectedJSONValue(v any, maxStrBytes int) any {
	switch x := v.(type) {
	case string:
		if len(x) <= maxStrBytes {
			return x
		}
		return truncateProjectedUTF8Bytes(x, maxStrBytes) + "…"
	case []any:
		if len(x) > 8 {
			out := make([]any, 0, 9)
			for _, item := range x[:8] {
				out = append(out, condenseProjectedJSONValue(item, maxStrBytes/2))
			}
			out = append(out, fmt.Sprintf("… (+%d items)", len(x)-8))
			return out
		}
		out := make([]any, 0, len(x))
		for _, item := range x {
			out = append(out, condenseProjectedJSONValue(item, maxStrBytes/2))
		}
		return out
	case map[string]any:
		out := make(map[string]any, min(len(x), 8))
		count := 0
		for k, val := range x {
			if count >= 8 {
				out["_omitted_keys"] = len(x) - count
				break
			}
			out[k] = condenseProjectedJSONValue(val, maxStrBytes/2)
			count++
		}
		return out
	default:
		return v
	}
}

func truncateProjectedUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) == 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimRight(s[:cut], "\r\n")
}

func boundProjectedToolInput(raw json.RawMessage, maxBytes int) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if maxBytes <= 0 || len(trimmed) <= maxBytes {
		return bytes.Clone(trimmed)
	}
	var obj map[string]any
	if json.Unmarshal(trimmed, &obj) == nil && len(obj) > 0 {
		priorityKeys := []string{
			"command", "cmd", "CommandLine", "command_line", "script",
			"path", "Path", "file_path", "filePath", "TargetFile", "cwd",
			"query", "Query", "pattern", "regex", "search",
			"Role", "role", "TypeName", "type_name", "description", "Description",
			"StartLine", "EndLine", "start_line", "end_line",
		}
		condensed := make(map[string]any, len(priorityKeys)+2)
		for _, k := range priorityKeys {
			if v, ok := obj[k]; ok {
				if s, isStr := v.(string); isStr {
					condensed[k] = FormatOutputPreview(s, 320)
				} else {
					condensed[k] = v
				}
			}
		}
		condensed["_truncated"] = true
		condensed["_original_bytes"] = len(trimmed)
		if encoded, err := json.Marshal(condensed); err == nil && len(encoded) <= maxBytes {
			return encoded
		}
	}
	preview := FormatOutputPreview(string(trimmed), min(maxBytes/2, 512))
	fallback, err := json.Marshal(map[string]any{
		"_truncated":      true,
		"_original_bytes": len(trimmed),
		"preview":         preview,
	})
	if err != nil {
		return nil
	}
	return fallback
}

func sanitizeProjectedAttachments(atts []protocol.ContextAttachment) []protocol.ContextAttachment {
	if len(atts) == 0 {
		return nil
	}
	out := make([]protocol.ContextAttachment, len(atts))
	for i, a := range atts {
		kind := strings.TrimSpace(a.Kind)
		if !strings.EqualFold(kind, protocol.ContextAttachmentSession) &&
			!strings.EqualFold(kind, protocol.ContextAttachmentRole) &&
			isProjectedInlineBinary(a.Content) {
			a.Content = ""
		}
		out[i] = a
	}
	return out
}

func isProjectedInlineBinary(content string) bool {
	trimmed := strings.TrimSpace(content)
	if len(trimmed) < 13 {
		return false
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		comma := strings.IndexByte(trimmed, ',')
		if comma >= 0 && strings.Contains(strings.ToLower(trimmed[5:comma]), ";base64") {
			return true
		}
	}
	if len(trimmed) < 512 {
		return false
	}
	nonWS := 0
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' || c == '-' || c == '_' {
			nonWS++
			continue
		}
		if c == '\r' || c == '\n' {
			continue
		}
		return false
	}
	return nonWS >= 512
}

func timelineMessagesNeedSanitize(msgs []TimelineMessage) bool {
	for i := range msgs {
		if projectedAttachmentsNeedSanitize(msgs[i].Attachments) {
			return true
		}
	}
	return false
}

func projectedAttachmentsNeedSanitize(atts []protocol.ContextAttachment) bool {
	for i := range atts {
		kind := strings.TrimSpace(atts[i].Kind)
		if strings.EqualFold(kind, protocol.ContextAttachmentSession) || strings.EqualFold(kind, protocol.ContextAttachmentRole) {
			continue
		}
		if isProjectedInlineBinary(atts[i].Content) {
			return true
		}
	}
	return false
}

// boundMobileStoredDiff keeps mobile projection memory bounded by dropping unified
// patches that would be stripped again on the mobile wire. File stats stay so the
// UI can still render the diff summary and fetch the full patch via DiffWorktree.
func boundMobileStoredDiff(p protocol.DiffUpdatedPayload) protocol.DiffUpdatedPayload {
	if len(p.Files) > 0 && len(p.Patch) > mobileInlineDiffPatchMaxBytes {
		p.Patch = ""
	} else if len(p.Files) == 0 && len(p.Patch) > mobileInlineDiffPatchTotalBudgetBytes {
		p.Patch = ""
	}
	return p
}
