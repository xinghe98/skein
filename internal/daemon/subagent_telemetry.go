package daemon

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// Stream timing thresholds matching internal/client/turn_metrics.go.
	subagentStreamPauseThreshold = 2500 * time.Millisecond
	subagentActiveStreamMinMs    = int64(200)
	subagentMaxPlausibleBatchTPS = 1500.0

	maxSubagentFinalReplyBytes = 12 * 1024
	maxSubagentPromptMetaBytes = 4 * 1024
	maxSubagentDeltaBufBytes   = 16 * 1024
)

type subagentTurnOutcome struct {
	ChildSessionID string
	FinalReply     string
	ChangedFiles   []string
	Additions      int
	Deletions      int
	DurationMs     int64
	ActiveStreamMs int64
	TTFTMs         int64
	TokensPerSec   float64
	Usage          *protocol.TokenUsage
	StopReason     string
	ErrorMessage   string
	Harness        protocol.HarnessKind
	Model          string
}

type subagentTurnTracker struct {
	harness         protocol.HarnessKind
	model           string
	worktreePath    string
	projectRoot     string
	pricingResolver protocol.PricingResolver

	startedAt      time.Time
	firstTokenAt   time.Time
	lastTokenAt    time.Time
	lastToolAt     time.Time
	activeStreamMs int64
	streamedUnits  int64

	deltaBuf      strings.Builder
	finalReply    string
	toolKinds     map[string]string
	touchedFiles  []string
	toolAdditions int
	toolDeletions int
	diffAdditions int
	diffDeletions int
	hasDiffTotals bool

	durationMs   int64
	usage        *protocol.TokenUsage
	stopReason   string
	errorMessage string
}

func newSubagentTurnTracker(
	harness protocol.HarnessKind,
	model string,
	worktreePath string,
	projectRoot string,
	pricingResolver protocol.PricingResolver,
	startedAt time.Time,
) *subagentTurnTracker {
	return &subagentTurnTracker{
		harness:         harness,
		model:           strings.TrimSpace(model),
		worktreePath:    worktreePath,
		projectRoot:     projectRoot,
		pricingResolver: pricingResolver,
		startedAt:       startedAt,
		toolKinds:       make(map[string]string),
	}
}

func (tr *subagentTurnTracker) observeEvent(env protocol.EventEnvelope) {
	ts := env.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	switch env.Type {
	case protocol.EventTurnStarted:
		if !env.Timestamp.IsZero() {
			tr.startedAt = env.Timestamp.UTC()
		} else if tr.startedAt.IsZero() {
			tr.startedAt = ts
		}
		var p protocol.TurnStartedPayload
		if json.Unmarshal(env.Payload, &p) == nil && p.Harness != "" {
			tr.harness = p.Harness
		}

	case protocol.EventMessageDelta:
		var p protocol.MessageDeltaPayload
		if json.Unmarshal(env.Payload, &p) != nil {
			return
		}
		if p.Role != "" && p.Role != protocol.RoleAssistant {
			return
		}
		if p.Delta == "" {
			return
		}
		tr.recordStreamDelta(p.Delta, ts)
		if tr.deltaBuf.Len() < maxSubagentDeltaBufBytes {
			rem := maxSubagentDeltaBufBytes - tr.deltaBuf.Len()
			if len(p.Delta) <= rem {
				tr.deltaBuf.WriteString(p.Delta)
			} else {
				tr.deltaBuf.WriteString(truncateUTF8Bytes(p.Delta, rem))
			}
		}

	case protocol.EventThoughtDelta:
		var p protocol.ThoughtDeltaPayload
		if json.Unmarshal(env.Payload, &p) != nil || p.Delta == "" {
			return
		}
		tr.recordStreamDelta(p.Delta, ts)

	case protocol.EventMessageCompleted:
		var p protocol.MessageCompletedPayload
		if json.Unmarshal(env.Payload, &p) != nil {
			return
		}
		if p.Role != "" && p.Role != protocol.RoleAssistant {
			return
		}
		if strings.TrimSpace(p.Content) != "" {
			tr.finalReply = p.Content
		}

	case protocol.EventToolCallStarted:
		if tr.lastToolAt.IsZero() || ts.After(tr.lastToolAt) {
			tr.lastToolAt = ts
		}
		var p protocol.ToolCallPayload
		if json.Unmarshal(env.Payload, &p) != nil {
			return
		}
		kind := strings.ToLower(strings.TrimSpace(p.Kind))
		if p.ToolCallID != "" {
			tr.toolKinds[p.ToolCallID] = kind
		}
		if isFileMutatingTool(kind, p.Name) {
			for _, loc := range p.Locations {
				tr.addTouchedFile(loc.Path)
			}
			for _, fp := range extractPathsFromToolInput(p.Input) {
				tr.addTouchedFile(fp)
			}
		}

	case protocol.EventToolCallUpdated:
		if tr.lastToolAt.IsZero() || ts.After(tr.lastToolAt) {
			tr.lastToolAt = ts
		}
		var p protocol.ToolCallUpdatePayload
		if json.Unmarshal(env.Payload, &p) != nil {
			return
		}
		kind := tr.toolKinds[p.ToolCallID]
		if p.Additions > 0 || p.Deletions > 0 || isFileMutatingTool(kind, "") {
			for _, loc := range p.Locations {
				tr.addTouchedFile(loc.Path)
			}
			tr.toolAdditions += p.Additions
			tr.toolDeletions += p.Deletions
		}
		status := strings.ToLower(strings.TrimSpace(p.Status))
		if status == "done" || status == "failed" {
			delete(tr.toolKinds, p.ToolCallID)
		}

	case protocol.EventWorkLogEntry:
		var p protocol.WorkLogPayload
		if json.Unmarshal(env.Payload, &p) != nil {
			return
		}
		for _, fp := range p.FilePaths {
			tr.addTouchedFile(fp)
		}
		if !tr.hasDiffTotals && (p.Additions > 0 || p.Deletions > 0) {
			tr.toolAdditions += p.Additions
			tr.toolDeletions += p.Deletions
		}

	case protocol.EventDiffUpdated:
		var p protocol.DiffUpdatedPayload
		if json.Unmarshal(env.Payload, &p) != nil {
			return
		}
		for _, f := range p.Files {
			tr.addTouchedFile(f.Path)
		}
		tr.diffAdditions = p.TotalAdditions
		tr.diffDeletions = p.TotalDeletions
		tr.hasDiffTotals = true

	case protocol.EventTurnCompleted:
		var p protocol.TurnCompletedPayload
		if json.Unmarshal(env.Payload, &p) != nil {
			return
		}
		if p.Harness != "" {
			tr.harness = p.Harness
		}
		if strings.TrimSpace(p.Model) != "" {
			tr.model = strings.TrimSpace(p.Model)
		}
		tr.stopReason = strings.TrimSpace(p.StopReason)
		if p.DurationMs > 0 {
			tr.durationMs = p.DurationMs
		} else if !tr.startedAt.IsZero() && ts.After(tr.startedAt) {
			tr.durationMs = ts.Sub(tr.startedAt).Milliseconds()
		}
		if p.Usage != nil {
			u := *p.Usage
			costUSD, costSrc := protocol.EstimateUsageCostWithResolver(tr.harness, tr.model, u, tr.pricingResolver)
			u.CostUSD = costUSD
			u.CostSource = costSrc
			tr.usage = &u
		}

	case protocol.EventSessionError:
		var p protocol.SessionErrorPayload
		if json.Unmarshal(env.Payload, &p) != nil {
			return
		}
		if msg := strings.TrimSpace(p.Error.Message); msg != "" {
			tr.errorMessage = msg
		}
		if tr.durationMs <= 0 && !tr.startedAt.IsZero() && ts.After(tr.startedAt) {
			tr.durationMs = ts.Sub(tr.startedAt).Milliseconds()
		}
	}
}

func (tr *subagentTurnTracker) recordStreamDelta(delta string, ts time.Time) {
	units := estimateSubagentTokenUnits(delta)
	if units <= 0 {
		return
	}
	if tr.firstTokenAt.IsZero() && !ts.IsZero() {
		tr.firstTokenAt = ts
	}
	if !tr.lastTokenAt.IsZero() && !ts.IsZero() && ts.After(tr.lastTokenAt) {
		gap := ts.Sub(tr.lastTokenAt)
		toolIntervened := !tr.lastToolAt.IsZero() && tr.lastToolAt.After(tr.lastTokenAt)
		if !toolIntervened && gap <= subagentStreamPauseThreshold {
			tr.activeStreamMs += gap.Milliseconds()
		}
	}
	if !ts.IsZero() && (tr.lastTokenAt.IsZero() || ts.After(tr.lastTokenAt)) {
		tr.lastTokenAt = ts
	}
	tr.streamedUnits += units
}

func (tr *subagentTurnTracker) addTouchedFile(raw string) {
	norm := normalizePeerPath(raw, tr.worktreePath, tr.projectRoot)
	if norm == "" {
		return
	}
	tr.touchedFiles = appendUniqueSorted(tr.touchedFiles, norm)
}

func (tr *subagentTurnTracker) snapshot(now time.Time) subagentTurnOutcome {
	reply := strings.TrimSpace(tr.finalReply)
	if reply == "" {
		reply = strings.TrimSpace(tr.deltaBuf.String())
	}
	if len(reply) > maxSubagentFinalReplyBytes {
		reply = truncateUTF8Bytes(reply, maxSubagentFinalReplyBytes)
	}

	durMs := tr.durationMs
	if durMs <= 0 && !tr.startedAt.IsZero() && !now.IsZero() && now.After(tr.startedAt) {
		durMs = now.Sub(tr.startedAt).Milliseconds()
	}

	var ttftMs int64
	if !tr.startedAt.IsZero() && !tr.firstTokenAt.IsZero() && tr.firstTokenAt.After(tr.startedAt) {
		ttftMs = tr.firstTokenAt.Sub(tr.startedAt).Milliseconds()
	}

	var tps float64
	if tr.usage != nil {
		_, _, _, outTok, reasonTok := protocol.EffectiveTokenComponents(tr.harness, *tr.usage)
		genTok := outTok + reasonTok
		genMs := resolveSubagentGenerationMs(tr.activeStreamMs, durMs, tr.firstTokenAt, tr.lastTokenAt, genTok)
		if genTok > 0 && genMs > 0 {
			tps = roundSubagentTPS(float64(genTok) / (float64(genMs) / 1000.0))
		}
		if durMs <= 0 {
			durMs = genMs
		}
	} else {
		estOut := subagentTokenUnitsToCount(tr.streamedUnits)
		if estOut <= 0 && reply != "" {
			estOut = subagentTokenUnitsToCount(estimateSubagentTokenUnits(reply))
		}
		if estOut > 0 {
			genMs := resolveSubagentGenerationMs(tr.activeStreamMs, durMs, tr.firstTokenAt, tr.lastTokenAt, estOut)
			if genMs > 0 {
				tps = roundSubagentTPS(float64(estOut) / (float64(genMs) / 1000.0))
			}
			if durMs <= 0 {
				durMs = genMs
			}
		}
	}

	additions := tr.toolAdditions
	deletions := tr.toolDeletions
	if tr.hasDiffTotals {
		additions = tr.diffAdditions
		deletions = tr.diffDeletions
	}

	var usageCopy *protocol.TokenUsage
	if tr.usage != nil {
		u := *tr.usage
		usageCopy = &u
	}

	return subagentTurnOutcome{
		FinalReply:     reply,
		ChangedFiles:   slices.Clone(tr.touchedFiles),
		Additions:      additions,
		Deletions:      deletions,
		DurationMs:     durMs,
		ActiveStreamMs: tr.activeStreamMs,
		TTFTMs:         ttftMs,
		TokensPerSec:   tps,
		Usage:          usageCopy,
		StopReason:     tr.stopReason,
		ErrorMessage:   tr.errorMessage,
		Harness:        tr.harness,
		Model:          tr.model,
	}
}

func resolveSubagentGenerationMs(activeStreamMs, durationMs int64, firstTokenAt, lastTokenAt time.Time, generatedTokens int64) int64 {
	if activeStreamMs >= subagentActiveStreamMinMs {
		if generatedTokens > 0 && durationMs > activeStreamMs {
			candidateTPS := float64(generatedTokens) / (float64(activeStreamMs) / 1000.0)
			if candidateTPS > subagentMaxPlausibleBatchTPS {
				return durationMs
			}
		}
		return activeStreamMs
	}
	if durationMs > 0 {
		return durationMs
	}
	if !firstTokenAt.IsZero() && !lastTokenAt.IsZero() && lastTokenAt.After(firstTokenAt) {
		if spanMs := lastTokenAt.Sub(firstTokenAt).Milliseconds(); spanMs >= 100 {
			return spanMs
		}
	}
	if activeStreamMs > 0 {
		return activeStreamMs
	}
	return 0
}

func estimateSubagentTokenUnits(text string) int64 {
	if text == "" {
		return 0
	}
	var units int64
	for _, r := range text {
		switch {
		case (r >= 0x2E80 && r <= 0x9FFF) ||
			(r >= 0xAC00 && r <= 0xD7AF) ||
			(r >= 0xF900 && r <= 0xFAFF) ||
			(r >= 0xFF00 && r <= 0xFFEF) ||
			(r >= 0x20000 && r <= 0x2FA1F):
			units += 67
		case r <= 0x7F && !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')):
			units += 30
		default:
			units += 25
		}
	}
	return units
}

func subagentTokenUnitsToCount(units int64) int64 {
	if units <= 0 {
		return 0
	}
	n := (units + 50) / 100
	if n < 1 {
		return 1
	}
	return n
}

func roundSubagentTPS(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return math.Round(v*10) / 10
}

// subagentWatcher observes a spawned child session's EventHub stream to update the parent
// session's canonical WorkLogEntry ("subagent" card) and auto-sleep ephemeral leaf workers
// cleanly upon terminal turn completion.
type subagentWatcher struct {
	coord        *PeerCoordinator
	parentID     string
	parentTurnID string
	entryID      string
	child        protocol.Session
	childTurnID  string
	prompt       string
	startedAt    time.Time

	// Protected by coord.mu for race-free deduplication with peer.watch.
	notifyParent   bool
	watchNote      string
	parentNotified bool

	sub       *Subscription
	subCancel func()

	mu           sync.Mutex
	tracker      *subagentTurnTracker
	onSettled    func(subagentTurnOutcome)
	settleOnce   sync.Once
	finalizeOnce sync.Once
	cancelOnce   sync.Once
	stopCh       chan struct{}
}

func (w *subagentWatcher) notifySettled(outcome subagentTurnOutcome) {
	w.settleOnce.Do(func() {
		if w.onSettled != nil {
			w.onSettled(outcome)
		}
	})
}

func (w *subagentWatcher) cancel() {
	w.cancelOnce.Do(func() {
		close(w.stopCh)
		if w.subCancel != nil {
			w.subCancel()
		}
	})
}

func (w *subagentWatcher) finalize(ctx context.Context, status string, summaryOverride string, emitWorkLog bool) {
	w.finalizeOnce.Do(func() {
		w.mu.Lock()
		outcome := w.tracker.snapshot(time.Now().UTC())
		w.mu.Unlock()

		if status == "" {
			status = "done"
		}
		summary := strings.TrimSpace(summaryOverride)
		if summary == "" {
			if status == "failed" && outcome.ErrorMessage != "" {
				summary = compactHandoffText(outcome.ErrorMessage, 240)
			} else if outcome.FinalReply != "" {
				summary = compactHandoffText(outcome.FinalReply, 240)
			}
		}

		harness := outcome.Harness
		if harness == "" {
			harness = w.child.Harness
		}
		model := outcome.Model
		if model == "" {
			model = w.child.Model
		}
		outcome.ChildSessionID = w.child.ID
		outcome.Harness = harness
		outcome.Model = model

		normStop := strings.ToLower(strings.TrimSpace(outcome.StopReason))
		switch {
		case strings.EqualFold(strings.TrimSpace(summaryOverride), "parent_cancelled") || normStop == "cancelled":
			outcome.StopReason = "cancelled"
		case status == "failed":
			outcome.StopReason = "error"
			if strings.TrimSpace(outcome.ErrorMessage) == "" && strings.TrimSpace(summaryOverride) != "" {
				outcome.ErrorMessage = strings.TrimSpace(summaryOverride)
			}
		case normStop == "":
			outcome.StopReason = "end_turn"
		default:
			outcome.StopReason = normStop
		}

		if emitWorkLog && strings.TrimSpace(w.parentID) != "" && w.coord != nil && w.coord.store != nil && w.coord.hub != nil {
			wl := protocol.WorkLogPayload{
				EntryID:   w.entryID,
				TurnID:    w.parentTurnID,
				Kind:      "subagent",
				Title:     w.child.Title,
				Summary:   summary,
				FilePaths: outcome.ChangedFiles,
				Additions: outcome.Additions,
				Deletions: outcome.Deletions,
				Status:    status,
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID:  w.child.ID,
					Role:            w.child.Role,
					Harness:         harness,
					Model:           model,
					ReasoningEffort: w.child.ReasoningEffort,
					Ephemeral:       w.child.Ephemeral,
					Prompt:          w.prompt,
					FinalReply:      outcome.FinalReply,
					DurationMs:      outcome.DurationMs,
					ActiveStreamMs:  outcome.ActiveStreamMs,
					TTFTMs:          outcome.TTFTMs,
					TokensPerSec:    outcome.TokensPerSec,
					Usage:           outcome.Usage,
				},
			}

			writeCtx := ctx
			if writeCtx == nil || writeCtx.Err() != nil {
				var cancelFn context.CancelFunc
				writeCtx, cancelFn = context.WithTimeout(context.Background(), 3*time.Second)
				defer cancelFn()
			}
			if env, err := w.coord.store.AppendEvent(writeCtx, w.parentID, w.parentTurnID, protocol.EventWorkLogEntry, wl); err == nil {
				w.coord.hub.Publish(env)
			}
		}

		// Notify direct-role waiter strictly AFTER the terminal WorkLogEntry is persisted & published.
		w.notifySettled(outcome)
	})
}

func (w *subagentWatcher) maybeAutoSleepEphemeral() {
	if !w.child.Ephemeral || w.coord == nil || w.coord.orch == nil {
		return
	}
	if w.coord.bgCtx.Err() != nil {
		return
	}
	sleepCtx, cancel := context.WithTimeout(w.coord.bgCtx, 5*time.Second)
	defer cancel()
	_ = w.coord.orch.AutoSleepEphemeralIfIdle(sleepCtx, w.child.ID)
}

func (w *subagentWatcher) run() {
	defer func() {
		w.coord.unregisterSubagentWatcher(w.child.ID, w)
		w.mu.Lock()
		fallback := w.tracker.snapshot(time.Now().UTC())
		w.mu.Unlock()
		fallback.ChildSessionID = w.child.ID
		if fallback.Harness == "" {
			fallback.Harness = w.child.Harness
		}
		if fallback.Model == "" {
			fallback.Model = w.child.Model
		}
		if strings.TrimSpace(fallback.StopReason) == "" {
			fallback.StopReason = "cancelled"
		}
		w.notifySettled(fallback)
		w.cancel()
		w.coord.bgWG.Done()
	}()

	if w.sub == nil {
		return
	}

	for {
		select {
		case <-w.coord.bgCtx.Done():
			return
		case <-w.stopCh:
			return
		case env, ok := <-w.sub.Events():
			if !ok {
				return
			}
			if env.SessionID != w.child.ID {
				continue
			}

			w.mu.Lock()
			w.tracker.observeEvent(env)
			w.mu.Unlock()

			switch env.Type {
			case protocol.EventTurnCompleted:
				if w.childTurnID != "" && env.TurnID != "" && env.TurnID != w.childTurnID {
					continue
				}
				var p protocol.TurnCompletedPayload
				_ = json.Unmarshal(env.Payload, &p)
				status := "done"
				sr := strings.ToLower(strings.TrimSpace(p.StopReason))
				if sr == "error" || sr == "cancelled" {
					status = "failed"
				}
				w.finalize(w.coord.bgCtx, status, "", true)
				w.maybeAutoSleepEphemeral()
				return

			case protocol.EventSessionError:
				var p protocol.SessionErrorPayload
				if json.Unmarshal(env.Payload, &p) == nil && p.Recoverable {
					continue
				}
				w.finalize(w.coord.bgCtx, "failed", p.Error.Message, true)
				w.maybeAutoSleepEphemeral()
				return

			case protocol.EventSessionUpdated:
				var sess protocol.Session
				if json.Unmarshal(env.Payload, &sess) == nil && sess.Status == protocol.SessionStopped {
					w.finalize(w.coord.bgCtx, "failed", "stopped", true)
					return
				}

			case protocol.EventSessionDeleted:
				w.finalize(w.coord.bgCtx, "failed", "deleted", true)
				return
			}
		}
	}
}

// extractLatestTurnTelemetry replays targetSessionID's latest turn events from SQLite
// and computes canonical reply, changed files, duration, throughput, TTFT, and cost-resolved usage.
func extractLatestTurnTelemetry(
	ctx context.Context,
	st *store.Store,
	pricingResolver protocol.PricingResolver,
	targetSessionID string,
	presence *protocol.PeerPresence,
) (subagentTurnOutcome, bool) {
	if st == nil || strings.TrimSpace(targetSessionID) == "" {
		return subagentTurnOutcome{}, false
	}

	sess, err := st.GetSession(ctx, targetSessionID)
	if err != nil {
		return subagentTurnOutcome{}, false
	}

	events, err := replayAllSessionEvents(ctx, st, targetSessionID, 0)
	if err != nil || len(events) == 0 {
		return subagentTurnOutcome{}, false
	}

	var wtPath, projRoot string
	if sess.SourceContext != nil {
		wtPath = strings.TrimSpace(sess.SourceContext.WorktreePath)
		projRoot = strings.TrimSpace(sess.SourceContext.RepoRoot)
	}
	if projRoot == "" {
		if proj, pErr := st.GetProject(ctx, sess.ProjectID); pErr == nil {
			projRoot = strings.TrimSpace(proj.RootPath)
		}
	}
	if wtPath == "" && strings.TrimSpace(sess.WorktreeID) != "" {
		if wt, wtErr := st.GetWorktree(ctx, sess.WorktreeID); wtErr == nil {
			wtPath = strings.TrimSpace(wt.Path)
		}
	}

	// Find the latest turn segment (starting from the last EventTurnStarted, if present).
	startIdx := 0
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Type == protocol.EventTurnStarted {
			startIdx = i
			break
		}
	}

	var startedAt time.Time
	if !events[startIdx].Timestamp.IsZero() {
		startedAt = events[startIdx].Timestamp.UTC()
	}

	tr := newSubagentTurnTracker(sess.Harness, sess.Model, wtPath, projRoot, pricingResolver, startedAt)
	hasTurnData := false
	for _, env := range events[startIdx:] {
		switch env.Type {
		case protocol.EventTurnStarted,
			protocol.EventMessageDelta,
			protocol.EventThoughtDelta,
			protocol.EventMessageCompleted,
			protocol.EventToolCallStarted,
			protocol.EventToolCallUpdated,
			protocol.EventWorkLogEntry,
			protocol.EventDiffUpdated,
			protocol.EventTurnCompleted,
			protocol.EventSessionError:
			hasTurnData = true
			tr.observeEvent(env)
		}
	}
	if presence != nil {
		for _, f := range presence.TouchedFiles {
			tr.addTouchedFile(f)
		}
	}
	if !hasTurnData {
		return subagentTurnOutcome{}, false
	}

	endRef := time.Time{}
	if len(events) > 0 {
		endRef = events[len(events)-1].Timestamp.UTC()
	}
	return tr.snapshot(endRef), true
}
