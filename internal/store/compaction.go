package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	// compactThoughtChunkMaxBytes caps a single compacted thought.delta payload so even
	// multi-megabyte reasoning runs never create an oversized replay frame.
	compactThoughtChunkMaxBytes = 256 * 1024
	// compactToolOutputChunkMaxBytes caps a single compacted tool.updated output_delta payload.
	compactToolOutputChunkMaxBytes = 256 * 1024
	// compactDeleteBatchSize stays well below SQLite's parameter limit during bulk deletes.
	compactDeleteBatchSize = 500
)

type compactEventRow struct {
	seq       uint64
	turnID    string
	eventType protocol.EventType
	payload   string
}

type compactionUpdate struct {
	seq         uint64
	payloadJSON string
}

type compactionPlan struct {
	updates    []compactionUpdate
	deleteSeqs []uint64
}

func (p compactionPlan) empty() bool {
	return len(p.updates) == 0 && len(p.deleteSeqs) == 0
}

type msgDeltaKey struct {
	turnID     string
	segmentIdx int
	msgID      string
}

type msgDeltaGroup struct {
	turnID         string
	origMsgID      string
	role           protocol.MessageRole
	seqs           []uint64
	firstDeltaLen  int
	hasIntervening bool
}

type thoughtKey struct {
	turnID     string
	segmentIdx int
	resolvedID string
}

type thoughtRow struct {
	seq       uint64
	origID    string
	delta     string
	duration  int64
	completed bool
}

type thoughtRun struct {
	turnID    string
	rows      []thoughtRow
	completed bool
}

type toolKey struct {
	turnID     string
	toolCallID string
}

type toolUpdateRow struct {
	seq     uint64
	payload protocol.ToolCallUpdatePayload
}

type toolUpdateRun struct {
	turnID     string
	toolCallID string
	hasStarted bool
	terminal   bool
	rows       []toolUpdateRow
}

// planSessionEventCompaction computes a lossless compaction plan for an ordered slice of
// session events (ascending seq). It applies three semantics-preserving rules:
//
//  1. Message deltas superseded by a matching EventMessageCompleted with non-empty Content
//     (outside steered turns and respecting user barriers) are deleted, keeping a single
//     empty-delta anchor at the earliest seq only when another event intervened or when the
//     completion payload omitted an explicit message_id.
//  2. Contiguous/same-block EventThoughtDelta runs (respecting user barriers and
//     completed->new-block splits) in completed thoughts or completed turns are coalesced
//     into <= 256 KiB chunks anchored at the earliest seq of each chunk.
//  3. EventToolCallUpdated runs for the same (turn_id, tool_call_id) (respecting
//     tool.started and approval boundaries) in terminal tool calls or completed turns are
//     coalesced with ordered OutputDelta concatenation and latest status/locations/diff stats.
func planSessionEventCompaction(
	rows []compactEventRow,
	completedTurns map[string]bool,
	compactOpenTurns bool,
	onlySupersededMessages bool,
) compactionPlan {
	var plan compactionPlan
	if len(rows) == 0 {
		return plan
	}

	// Pre-scan for steered turns so Rule 1 never strips post-steer deltas that
	// stripSteerCombinedPrefix relies on during replay.
	steeredTurns := make(map[string]bool)
	for _, r := range rows {
		if r.eventType == protocol.EventTurnSteered {
			steeredTurns[r.turnID] = true
		}
	}

	segmentIdx := 0
	activeMsgDeltas := make(map[msgDeltaKey]*msgDeltaGroup)
	activeThoughts := make(map[thoughtKey]*thoughtRun)
	var closedThoughtRuns []*thoughtRun
	startedTools := make(map[toolKey]bool)
	activeToolUpdates := make(map[toolKey]*toolUpdateRun)
	var closedToolRuns []*toolUpdateRun

	markAllMsgDeltasIntervening := func(except *msgDeltaKey) {
		for k, g := range activeMsgDeltas {
			if except != nil && k == *except {
				continue
			}
			g.hasIntervening = true
		}
	}
	flushAllThoughts := func() {
		if len(activeThoughts) == 0 {
			return
		}
		for k, run := range activeThoughts {
			closedThoughtRuns = append(closedThoughtRuns, run)
			delete(activeThoughts, k)
		}
	}
	flushAllToolUpdates := func() {
		if len(activeToolUpdates) == 0 {
			return
		}
		for k, run := range activeToolUpdates {
			closedToolRuns = append(closedToolRuns, run)
			delete(activeToolUpdates, k)
		}
	}

	for _, r := range rows {
		switch r.eventType {
		case protocol.EventTurnStarted, protocol.EventTurnSteered:
			markAllMsgDeltasIntervening(nil)
			flushAllThoughts()
			segmentIdx++

		case protocol.EventMessageDelta:
			var p protocol.MessageDeltaPayload
			if json.Unmarshal([]byte(r.payload), &p) != nil {
				markAllMsgDeltasIntervening(nil)
				continue
			}
			role := p.Role
			if role == "" {
				role = protocol.RoleAssistant
			}
			resolvedID := p.MessageID
			if resolvedID == "" {
				resolvedID = "msg-" + r.turnID
			}
			key := msgDeltaKey{
				turnID:     r.turnID,
				segmentIdx: segmentIdx,
				msgID:      resolvedID,
			}
			markAllMsgDeltasIntervening(&key)
			g := activeMsgDeltas[key]
			if g == nil {
				g = &msgDeltaGroup{
					turnID:        r.turnID,
					origMsgID:     p.MessageID,
					role:          role,
					firstDeltaLen: len(p.Delta),
				}
				activeMsgDeltas[key] = g
			} else if g.role != role {
				// Role mismatch for same message ID: keep untouched for safety.
				g.hasIntervening = true
				continue
			}
			g.seqs = append(g.seqs, r.seq)

		case protocol.EventMessageCompleted:
			var p protocol.MessageCompletedPayload
			if json.Unmarshal([]byte(r.payload), &p) != nil || p.Content == "" {
				markAllMsgDeltasIntervening(nil)
				continue
			}
			role := p.Role
			if role == "" {
				role = protocol.RoleAssistant
			}

			var matchedKey *msgDeltaKey
			var matchedGroup *msgDeltaGroup
			if p.MessageID != "" {
				k := msgDeltaKey{
					turnID:     r.turnID,
					segmentIdx: segmentIdx,
					msgID:      p.MessageID,
				}
				if g, ok := activeMsgDeltas[k]; ok {
					matchedKey = &k
					matchedGroup = g
				}
			} else if r.turnID != "" {
				var candKey msgDeltaKey
				var candGroup *msgDeltaGroup
				matchCount := 0
				for k, g := range activeMsgDeltas {
					if k.turnID == r.turnID && k.segmentIdx == segmentIdx && g.role == role {
						candKey = k
						candGroup = g
						matchCount++
					}
				}
				if matchCount == 1 {
					matchedKey = &candKey
					matchedGroup = candGroup
				}
			}

			markAllMsgDeltasIntervening(matchedKey)
			if matchedKey == nil || matchedGroup == nil {
				continue
			}
			delete(activeMsgDeltas, *matchedKey)
			if steeredTurns[r.turnID] || matchedGroup.role != role || len(matchedGroup.seqs) == 0 {
				continue
			}

			if !matchedGroup.hasIntervening && p.MessageID == matchedGroup.origMsgID {
				plan.deleteSeqs = append(plan.deleteSeqs, matchedGroup.seqs...)
			} else {
				// Preserve first seq as a lightweight anchor for timeline ordering and ID scoping.
				if matchedGroup.firstDeltaLen > 0 {
					anchorJSON, err := json.Marshal(protocol.MessageDeltaPayload{
						MessageID: matchedGroup.origMsgID,
						Role:      matchedGroup.role,
						Delta:     "",
					})
					if err != nil {
						continue
					}
					plan.updates = append(plan.updates, compactionUpdate{
						seq:         matchedGroup.seqs[0],
						payloadJSON: string(anchorJSON),
					})
				}
				if len(matchedGroup.seqs) > 1 {
					plan.deleteSeqs = append(plan.deleteSeqs, matchedGroup.seqs[1:]...)
				}
			}

		case protocol.EventThoughtDelta:
			markAllMsgDeltasIntervening(nil)
			if onlySupersededMessages {
				continue
			}
			var p protocol.ThoughtDeltaPayload
			if json.Unmarshal([]byte(r.payload), &p) != nil {
				continue
			}
			resolvedID := p.ThoughtID
			if resolvedID == "" {
				resolvedID = "th-" + r.turnID
			}
			key := thoughtKey{
				turnID:     r.turnID,
				segmentIdx: segmentIdx,
				resolvedID: resolvedID,
			}
			run := activeThoughts[key]
			if run != nil && run.completed && p.Delta != "" {
				// Matches projection.go findOrScopeThoughtBlockForEvent: a non-empty delta
				// after Completed=true starts a new ThoughtBlock.
				closedThoughtRuns = append(closedThoughtRuns, run)
				run = nil
			}
			if run == nil {
				run = &thoughtRun{turnID: r.turnID}
				activeThoughts[key] = run
			}
			run.rows = append(run.rows, thoughtRow{
				seq:       r.seq,
				origID:    p.ThoughtID,
				delta:     p.Delta,
				duration:  p.DurationMs,
				completed: p.Completed,
			})
			if p.Completed {
				run.completed = true
			}

		case protocol.EventToolCallStarted:
			markAllMsgDeltasIntervening(nil)
			if onlySupersededMessages {
				continue
			}
			var p protocol.ToolCallPayload
			if json.Unmarshal([]byte(r.payload), &p) == nil && p.ToolCallID != "" {
				key := toolKey{turnID: r.turnID, toolCallID: p.ToolCallID}
				if run := activeToolUpdates[key]; run != nil {
					closedToolRuns = append(closedToolRuns, run)
					delete(activeToolUpdates, key)
				}
				startedTools[key] = true
			}

		case protocol.EventApprovalRequested, protocol.EventApprovalResolved:
			markAllMsgDeltasIntervening(nil)
			if onlySupersededMessages {
				continue
			}
			// Never reorder tool.updated rows across approval request/resolution boundaries.
			flushAllToolUpdates()

		case protocol.EventToolCallUpdated:
			markAllMsgDeltasIntervening(nil)
			if onlySupersededMessages {
				continue
			}
			var p protocol.ToolCallUpdatePayload
			if json.Unmarshal([]byte(r.payload), &p) != nil || p.ToolCallID == "" {
				continue
			}
			key := toolKey{turnID: r.turnID, toolCallID: p.ToolCallID}
			run := activeToolUpdates[key]
			if run == nil {
				run = &toolUpdateRun{
					turnID:     r.turnID,
					toolCallID: p.ToolCallID,
					hasStarted: startedTools[key],
				}
				activeToolUpdates[key] = run
			}
			run.rows = append(run.rows, toolUpdateRow{seq: r.seq, payload: p})
			if p.Status == "done" || p.Status == "failed" {
				run.terminal = true
			}

		default:
			markAllMsgDeltasIntervening(nil)
		}
	}

	if onlySupersededMessages {
		sort.Slice(plan.deleteSeqs, func(i, j int) bool { return plan.deleteSeqs[i] < plan.deleteSeqs[j] })
		return plan
	}

	flushAllThoughts()
	flushAllToolUpdates()

	// Emit Rule 2 (thought.delta coalescing) updates & deletes.
	for _, run := range closedThoughtRuns {
		if len(run.rows) < 2 {
			continue
		}
		if !run.completed && !compactOpenTurns && !completedTurns[run.turnID] {
			continue
		}
		planThoughtRunCompaction(&plan, run)
	}

	// Emit Rule 3 (tool.updated coalescing) updates & deletes.
	for _, run := range closedToolRuns {
		if len(run.rows) < 2 {
			continue
		}
		if !run.terminal && !compactOpenTurns && !completedTurns[run.turnID] {
			continue
		}
		planToolRunCompaction(&plan, run)
	}

	sort.Slice(plan.deleteSeqs, func(i, j int) bool { return plan.deleteSeqs[i] < plan.deleteSeqs[j] })
	return plan
}

func planThoughtRunCompaction(plan *compactionPlan, run *thoughtRun) {
	type thoughtChunk struct {
		anchorSeq uint64
		origID    string
		delta     string
	}
	var chunks []thoughtChunk
	var deletes []uint64
	var finalDuration int64
	for _, r := range run.rows {
		if r.duration > 0 {
			finalDuration = r.duration
		}
	}

	for i := 0; i < len(run.rows); {
		anchor := run.rows[i]
		var b strings.Builder
		b.WriteString(anchor.delta)
		j := i + 1
		for j < len(run.rows) && b.Len()+len(run.rows[j].delta) <= compactThoughtChunkMaxBytes {
			b.WriteString(run.rows[j].delta)
			deletes = append(deletes, run.rows[j].seq)
			j++
		}
		chunks = append(chunks, thoughtChunk{
			anchorSeq: anchor.seq,
			origID:    anchor.origID,
			delta:     b.String(),
		})
		i = j
	}
	// Idempotency guard: if chunking deletes zero rows, emit no updates.
	if len(deletes) == 0 {
		return
	}

	updates := make([]compactionUpdate, 0, len(chunks))
	for idx, ch := range chunks {
		payload := protocol.ThoughtDeltaPayload{
			ThoughtID: ch.origID,
			Delta:     ch.delta,
		}
		if idx == len(chunks)-1 {
			payload.DurationMs = finalDuration
			payload.Completed = run.completed
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return
		}
		updates = append(updates, compactionUpdate{
			seq:         ch.anchorSeq,
			payloadJSON: string(raw),
		})
	}
	plan.updates = append(plan.updates, updates...)
	plan.deleteSeqs = append(plan.deleteSeqs, deletes...)
}

func planToolRunCompaction(plan *compactionPlan, run *toolUpdateRun) {
	var (
		finalStatus    string
		finalLocations []protocol.FileLocation
		finalAdditions int
		finalDeletions int
		totalOutBytes  int
	)
	for _, r := range run.rows {
		if r.payload.Status != "" {
			finalStatus = r.payload.Status
		}
		if len(r.payload.Locations) > 0 {
			finalLocations = r.payload.Locations
		}
		if r.payload.Additions != 0 {
			finalAdditions = r.payload.Additions
		}
		if r.payload.Deletions != 0 {
			finalDeletions = r.payload.Deletions
		}
		totalOutBytes += len(r.payload.OutputDelta)
	}

	// Fast path: entire tool output fits in a single compacted row (99.99% of tool calls).
	if totalOutBytes <= compactToolOutputChunkMaxBytes {
		var outBuf strings.Builder
		if totalOutBytes > 0 {
			outBuf.Grow(totalOutBytes)
			for _, r := range run.rows {
				outBuf.WriteString(r.payload.OutputDelta)
			}
		}
		anchorIdx := 0
		if run.hasStarted {
			// Keep the last seq when tool.started exists so LastSeq and UpdatedAt match exactly.
			anchorIdx = len(run.rows) - 1
		}
		merged := protocol.ToolCallUpdatePayload{
			ToolCallID:  run.toolCallID,
			Status:      finalStatus,
			OutputDelta: outBuf.String(),
			Locations:   finalLocations,
			Additions:   finalAdditions,
			Deletions:   finalDeletions,
		}
		raw, err := json.Marshal(merged)
		if err != nil {
			return
		}
		plan.updates = append(plan.updates, compactionUpdate{
			seq:         run.rows[anchorIdx].seq,
			payloadJSON: string(raw),
		})
		for i, r := range run.rows {
			if i != anchorIdx {
				plan.deleteSeqs = append(plan.deleteSeqs, r.seq)
			}
		}
		return
	}

	// Chunked path for oversized tool output streams (> 256 KiB): split into bounded chunks,
	// keeping final status/locations/diff stats on the last chunk anchored at the last seq.
	type toolChunk struct {
		anchorSeq uint64
		output    string
	}
	var chunks []toolChunk
	var deletes []uint64
	for i := 0; i < len(run.rows); {
		var b strings.Builder
		b.WriteString(run.rows[i].payload.OutputDelta)
		j := i + 1
		for j < len(run.rows) && b.Len()+len(run.rows[j].payload.OutputDelta) <= compactToolOutputChunkMaxBytes {
			b.WriteString(run.rows[j].payload.OutputDelta)
			j++
		}
		isLast := j == len(run.rows)
		anchorIdx := i
		if isLast && run.hasStarted {
			anchorIdx = j - 1
		}
		for k := i; k < j; k++ {
			if k != anchorIdx {
				deletes = append(deletes, run.rows[k].seq)
			}
		}
		chunks = append(chunks, toolChunk{
			anchorSeq: run.rows[anchorIdx].seq,
			output:    b.String(),
		})
		i = j
	}
	if len(deletes) == 0 {
		return
	}

	updates := make([]compactionUpdate, 0, len(chunks))
	for idx, ch := range chunks {
		payload := protocol.ToolCallUpdatePayload{
			ToolCallID:  run.toolCallID,
			OutputDelta: ch.output,
		}
		if idx == len(chunks)-1 {
			payload.Status = finalStatus
			payload.Locations = finalLocations
			payload.Additions = finalAdditions
			payload.Deletions = finalDeletions
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return
		}
		updates = append(updates, compactionUpdate{
			seq:         ch.anchorSeq,
			payloadJSON: string(raw),
		})
	}
	plan.updates = append(plan.updates, updates...)
	plan.deleteSeqs = append(plan.deleteSeqs, deletes...)
}

func applyCompactionPlanTx(ctx context.Context, tx *sql.Tx, plan compactionPlan) error {
	if plan.empty() {
		return nil
	}
	if len(plan.updates) > 0 {
		stmt, err := tx.PrepareContext(ctx, `UPDATE session_events SET payload_json = ? WHERE seq = ?`)
		if err != nil {
			return fmt.Errorf("store: prepare compaction update: %w", err)
		}
		defer stmt.Close()
		for _, u := range plan.updates {
			if _, err := stmt.ExecContext(ctx, u.payloadJSON, u.seq); err != nil {
				return fmt.Errorf("store: apply compaction update seq=%d: %w", u.seq, err)
			}
		}
	}
	for start := 0; start < len(plan.deleteSeqs); start += compactDeleteBatchSize {
		end := min(start+compactDeleteBatchSize, len(plan.deleteSeqs))
		batch := plan.deleteSeqs[start:end]
		var q strings.Builder
		q.WriteString(`DELETE FROM session_events WHERE seq IN (`)
		args := make([]any, len(batch))
		for i, seq := range batch {
			if i > 0 {
				q.WriteByte(',')
			}
			q.WriteByte('?')
			args[i] = seq
		}
		q.WriteByte(')')
		if _, err := tx.ExecContext(ctx, q.String(), args...); err != nil {
			return fmt.Errorf("store: apply compaction delete batch (%d rows): %w", len(batch), err)
		}
	}
	return nil
}

// compactTurnEventsTx runs incremental compaction for a single (sessionID, turnID)
// inside an open AppendEvent transaction. It scans from the earliest seq of turnID
// so interleaved session-level events (e.g. turn_id == "" approvals/tool events)
// are accurately observed as barriers, while restricting mutations to turnID.
func compactTurnEventsTx(ctx context.Context, tx *sql.Tx, sessionID, turnID string, onlySupersededMessages bool) error {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(turnID) == "" {
		return nil
	}
	var minSeq sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
		SELECT MIN(seq) FROM session_events WHERE session_id = ? AND turn_id = ?
	`, sessionID, turnID).Scan(&minSeq); err != nil {
		return fmt.Errorf("store: find min seq for turn compaction (%s/%s): %w", sessionID, turnID, err)
	}
	if !minSeq.Valid || minSeq.Int64 <= 0 {
		return nil
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT seq, turn_id, event_type, payload_json
		FROM session_events
		WHERE session_id = ? AND seq >= ?
		ORDER BY seq ASC
	`, sessionID, minSeq.Int64)
	if err != nil {
		return fmt.Errorf("store: query turn events for compaction (%s/%s): %w", sessionID, turnID, err)
	}
	defer rows.Close()

	var (
		evRows   []compactEventRow
		turnSeqs = make(map[uint64]bool)
	)
	for rows.Next() {
		var (
			r   compactEventRow
			typ string
		)
		if err := rows.Scan(&r.seq, &r.turnID, &typ, &r.payload); err != nil {
			return fmt.Errorf("store: scan turn event for compaction: %w", err)
		}
		r.eventType = protocol.EventType(typ)
		evRows = append(evRows, r)
		if r.turnID == turnID {
			turnSeqs[r.seq] = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate turn events for compaction: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("store: close turn compaction rows: %w", err)
	}
	if len(turnSeqs) < 2 {
		return nil
	}

	completed := map[string]bool{turnID: !onlySupersededMessages}
	rawPlan := planSessionEventCompaction(evRows, completed, false, onlySupersededMessages)
	if rawPlan.empty() {
		return nil
	}

	// Restrict mutations strictly to rows owned by turnID.
	var filtered compactionPlan
	for _, u := range rawPlan.updates {
		if turnSeqs[u.seq] {
			filtered.updates = append(filtered.updates, u)
		}
	}
	for _, seq := range rawPlan.deleteSeqs {
		if turnSeqs[seq] {
			filtered.deleteSeqs = append(filtered.deleteSeqs, seq)
		}
	}
	return applyCompactionPlanTx(ctx, tx, filtered)
}

// compactHistoricalStreamingEvents runs on Store.Open to coalesce pre-existing high-frequency
// streaming rows (thought.delta, superseded message.delta, and tool.updated) per session in
// bounded WAL transactions without lowering sqlite_sequence or altering replay projection state.
func (s *Store) compactHistoricalStreamingEvents(ctx context.Context) error {
	type candidateSession struct {
		id     string
		status string
	}
	rows, err := s.writeDB.QueryContext(ctx, `
		SELECT e.session_id, COALESCE(s.status, 'idle')
		FROM session_events e
		LEFT JOIN sessions s ON s.id = e.session_id
		WHERE e.event_type IN (?, ?, ?)
		GROUP BY e.session_id
		HAVING COUNT(*) > 1 OR SUM(CASE WHEN e.event_type = ? THEN 1 ELSE 0 END) > 0
	`,
		string(protocol.EventThoughtDelta),
		string(protocol.EventMessageDelta),
		string(protocol.EventToolCallUpdated),
		string(protocol.EventMessageDelta),
	)
	if err != nil {
		return fmt.Errorf("store: find compaction candidate sessions: %w", err)
	}
	var candidates []candidateSession
	for rows.Next() {
		var c candidateSession
		if err := rows.Scan(&c.id, &c.status); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: scan compaction candidate session: %w", err)
		}
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("store: iterate compaction candidates: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("store: close compaction candidates: %w", err)
	}

	for _, cand := range candidates {
		if err := s.compactSessionHistory(ctx, cand.id, cand.status); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) compactSessionHistory(ctx context.Context, sessionID, sessionStatus string) error {
	evRows, err := loadSessionCompactRows(ctx, s.writeDB, sessionID)
	if err != nil {
		return err
	}
	if len(evRows) < 2 {
		return nil
	}

	completedTurns := make(map[string]bool)
	var activeTurnID string
	for _, r := range evRows {
		switch r.eventType {
		case protocol.EventTurnStarted:
			tid := r.turnID
			if tid == "" {
				var p protocol.TurnStartedPayload
				if json.Unmarshal([]byte(r.payload), &p) == nil {
					tid = p.TurnID
				}
			}
			if activeTurnID != "" && tid != "" && tid != activeTurnID {
				completedTurns[activeTurnID] = true
			}
			if tid != "" {
				activeTurnID = tid
			}
		case protocol.EventTurnCompleted:
			tid := r.turnID
			if tid == "" {
				var p protocol.TurnCompletedPayload
				if json.Unmarshal([]byte(r.payload), &p) == nil {
					tid = p.TurnID
				}
			}
			if tid != "" {
				completedTurns[tid] = true
				if tid == activeTurnID {
					activeTurnID = ""
				}
			}
		}
	}

	sessionClosed := sessionStatus != string(protocol.SessionRunning)
	plan := planSessionEventCompaction(evRows, completedTurns, sessionClosed, false)
	if plan.empty() {
		return nil
	}

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin session compaction tx (%s): %w", sessionID, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := applyCompactionPlanTx(ctx, tx, plan); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit session compaction tx (%s): %w", sessionID, err)
	}
	return nil
}

func loadSessionCompactRows(ctx context.Context, db *sql.DB, sessionID string) ([]compactEventRow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT seq, turn_id, event_type, payload_json
		FROM session_events
		WHERE session_id = ?
		ORDER BY seq ASC
	`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: load session events for compaction (%s): %w", sessionID, err)
	}
	defer rows.Close()

	var evRows []compactEventRow
	for rows.Next() {
		var (
			r   compactEventRow
			typ string
		)
		if err := rows.Scan(&r.seq, &r.turnID, &typ, &r.payload); err != nil {
			return nil, fmt.Errorf("store: scan session event for compaction (%s): %w", sessionID, err)
		}
		r.eventType = protocol.EventType(typ)
		evRows = append(evRows, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate session events for compaction (%s): %w", sessionID, err)
	}
	return evRows, nil
}
