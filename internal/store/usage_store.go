package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	maxUsageTZOffsetMinutes = 14 * 60
	maxUsageRecentSessions  = 20
	maxUsageAllDenseDays    = 90
)

// UsageRecord represents one persisted local turn usage ledger entry stored in
// SQLite `usage_records`. Deleting a session or project never removes these rows.
type UsageRecord struct {
	EventSeq         uint64               `json:"event_seq,omitempty"`
	SessionID        string               `json:"session_id"`
	TurnID           string               `json:"turn_id,omitempty"`
	ProjectID        string               `json:"project_id,omitempty"`
	ProjectName      string               `json:"project_name,omitempty"`
	SessionTitle     string               `json:"session_title,omitempty"`
	Harness          protocol.HarnessKind `json:"harness,omitempty"`
	Model            string               `json:"model,omitempty"`
	StopReason       string               `json:"stop_reason,omitempty"`
	InputTokens      int64                `json:"input_tokens"`
	OutputTokens     int64                `json:"output_tokens"`
	ReasoningTokens  int64                `json:"reasoning_tokens,omitempty"`
	CachedTokens     int64                `json:"cached_tokens,omitempty"`
	CacheWriteTokens int64                `json:"cache_write_tokens,omitempty"`
	TotalTokens      int64                `json:"total_tokens"`
	CostUSD          float64              `json:"cost_usd"`
	CostSource       string               `json:"cost_source,omitempty"`
	DurationMs       int64                `json:"duration_ms,omitempty"`
	CreatedAt        time.Time            `json:"created_at"`
}

const insertUsageRecordSQL = `
	INSERT OR IGNORE INTO usage_records (
		event_seq, session_id, turn_id, project_id, project_name, session_title,
		harness, model, stop_reason,
		input_tokens, output_tokens, reasoning_tokens, cached_tokens, cache_write_tokens, total_tokens,
		cost_usd, cost_source, duration_ms, created_at_ms
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`

// RecordUsage persists a local usage record via writeDB.
// Duplicate non-zero EventSeq values are ignored idempotently so turns are never double-counted.
func (s *Store) RecordUsage(ctx context.Context, rec UsageRecord) error {
	rec = normalizeUsageRecordWithResolver(rec, s.PricingResolver())
	if rec.SessionID == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}

	var eventSeq sql.NullInt64
	if rec.EventSeq > 0 {
		eventSeq = sql.NullInt64{Int64: int64(rec.EventSeq), Valid: true}
	}

	if _, err := s.writeDB.ExecContext(ctx, insertUsageRecordSQL,
		eventSeq, rec.SessionID, rec.TurnID, rec.ProjectID, rec.ProjectName, rec.SessionTitle,
		string(rec.Harness), rec.Model, rec.StopReason,
		rec.InputTokens, rec.OutputTokens, rec.ReasoningTokens, rec.CachedTokens, rec.CacheWriteTokens, rec.TotalTokens,
		rec.CostUSD, rec.CostSource, rec.DurationMs, rec.CreatedAt.UTC().UnixMilli(),
	); err != nil {
		return fmt.Errorf("store: record usage for session %q: %w", rec.SessionID, err)
	}
	return nil
}

func normalizeUsageRecord(rec UsageRecord) UsageRecord {
	return normalizeUsageRecordWithResolver(rec, nil)
}

func normalizeUsageRecordWithResolver(rec UsageRecord, resolver protocol.PricingResolver) UsageRecord {
	rec.SessionID = strings.TrimSpace(rec.SessionID)
	rec.TurnID = strings.TrimSpace(rec.TurnID)
	rec.ProjectID = strings.TrimSpace(rec.ProjectID)
	rec.ProjectName = strings.TrimSpace(rec.ProjectName)
	rec.SessionTitle = strings.TrimSpace(rec.SessionTitle)
	rec.Harness = protocol.HarnessKind(strings.ToLower(strings.TrimSpace(string(rec.Harness))))
	rec.Model = strings.TrimSpace(rec.Model)
	rec.StopReason = strings.TrimSpace(rec.StopReason)

	rec.InputTokens = clampNonNegativeInt64(rec.InputTokens)
	rec.OutputTokens = clampNonNegativeInt64(rec.OutputTokens)
	rec.ReasoningTokens = clampNonNegativeInt64(rec.ReasoningTokens)
	rec.CachedTokens = clampNonNegativeInt64(rec.CachedTokens)
	rec.CacheWriteTokens = clampNonNegativeInt64(rec.CacheWriteTokens)
	rec.TotalTokens = clampNonNegativeInt64(rec.TotalTokens)
	rec.DurationMs = clampNonNegativeInt64(rec.DurationMs)
	rec.CostUSD = sanitizeCostUSD(rec.CostUSD)

	tokUsage := protocol.TokenUsage{
		InputTokens:      rec.InputTokens,
		OutputTokens:     rec.OutputTokens,
		ReasoningTokens:  rec.ReasoningTokens,
		CachedTokens:     rec.CachedTokens,
		CacheWriteTokens: rec.CacheWriteTokens,
		CostUSD:          rec.CostUSD,
		CostSource:       rec.CostSource,
	}

	if rec.TotalTokens <= 0 {
		rec.TotalTokens = protocol.EffectiveTotalTokens(rec.Harness, tokUsage)
	}

	normSrc := normalizeUsageCostSource(rec.CostSource)
	if normSrc == "" {
		if rec.CostUSD > 0 || rec.TotalTokens > 0 {
			rec.CostUSD, rec.CostSource = protocol.EstimateUsageCostWithResolver(rec.Harness, rec.Model, tokUsage, resolver)
		} else {
			rec.CostUSD = 0
			rec.CostSource = protocol.UsageCostSourceUnknown
		}
	} else {
		rec.CostSource = normSrc
		rec.CostUSD = roundUsageCostUSD(rec.CostUSD)
	}

	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	} else {
		rec.CreatedAt = rec.CreatedAt.UTC()
	}
	return rec
}

// backfillUsageFromEvents idempotently populates usage_records from historical
// `turn.completed` rows in session_events that do not yet have a corresponding
// usage_records.event_seq entry.
func backfillUsageFromEvents(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `
		SELECT e.seq, e.session_id, e.turn_id, e.payload_json, e.created_at_ms,
		       COALESCE(s.project_id, ''), COALESCE(p.name, ''), COALESCE(s.title, ''),
		       COALESCE(s.harness, ''), COALESCE(s.model, '')
		FROM session_events e
		LEFT JOIN sessions s ON s.id = e.session_id
		LEFT JOIN projects p ON p.id = s.project_id
		WHERE e.event_type = ?
		  AND NOT EXISTS (
		      SELECT 1 FROM usage_records u WHERE u.event_seq = e.seq
		  )
		ORDER BY e.seq ASC
	`, string(protocol.EventTurnCompleted))
	if err != nil {
		return fmt.Errorf("store: query turn.completed events for usage backfill: %w", err)
	}

	var toInsert []UsageRecord
	for rows.Next() {
		var (
			seq         uint64
			sessionID   string
			eventTurnID string
			payloadJSON string
			createdMs   int64
			projectID   string
			projectName string
			sessTitle   string
			sessHarness string
			sessModel   string
		)
		if err := rows.Scan(
			&seq, &sessionID, &eventTurnID, &payloadJSON, &createdMs,
			&projectID, &projectName, &sessTitle, &sessHarness, &sessModel,
		); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: scan turn.completed event for usage backfill: %w", err)
		}

		var payload protocol.TurnCompletedPayload
		if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
			// Skip malformed legacy event payloads rather than blocking store startup.
			continue
		}
		if payload.Usage == nil && strings.EqualFold(strings.TrimSpace(payload.StopReason), "cancelled") {
			continue
		}

		harness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(string(payload.Harness))))
		if harness == "" {
			harness = protocol.HarnessKind(strings.ToLower(strings.TrimSpace(sessHarness)))
		}
		model := strings.TrimSpace(payload.Model)
		if model == "" {
			model = strings.TrimSpace(sessModel)
		}
		turnID := strings.TrimSpace(payload.TurnID)
		if turnID == "" {
			turnID = strings.TrimSpace(eventTurnID)
		}

		rec := UsageRecord{
			EventSeq:     seq,
			SessionID:    sessionID,
			TurnID:       turnID,
			ProjectID:    projectID,
			ProjectName:  projectName,
			SessionTitle: sessTitle,
			Harness:      harness,
			Model:        model,
			StopReason:   payload.StopReason,
			DurationMs:   payload.DurationMs,
			CreatedAt:    time.UnixMilli(createdMs).UTC(),
		}
		if payload.Usage != nil {
			rec.InputTokens = payload.Usage.InputTokens
			rec.OutputTokens = payload.Usage.OutputTokens
			rec.ReasoningTokens = payload.Usage.ReasoningTokens
			rec.CachedTokens = payload.Usage.CachedTokens
			rec.CacheWriteTokens = payload.Usage.CacheWriteTokens
			rec.CostUSD = payload.Usage.CostUSD
			rec.CostSource = payload.Usage.CostSource
		} else {
			rec.CostSource = protocol.UsageCostSourceUnknown
		}

		rec = normalizeUsageRecord(rec)
		if rec.SessionID == "" {
			continue
		}
		toInsert = append(toInsert, rec)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("store: iterate turn.completed events for usage backfill: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("store: close usage backfill cursor: %w", err)
	}

	if len(toInsert) == 0 {
		return nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin usage backfill tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, insertUsageRecordSQL)
	if err != nil {
		return fmt.Errorf("store: prepare usage backfill stmt: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, rec := range toInsert {
		var eventSeq sql.NullInt64
		if rec.EventSeq > 0 {
			eventSeq = sql.NullInt64{Int64: int64(rec.EventSeq), Valid: true}
		}
		if _, err := stmt.ExecContext(ctx,
			eventSeq, rec.SessionID, rec.TurnID, rec.ProjectID, rec.ProjectName, rec.SessionTitle,
			string(rec.Harness), rec.Model, rec.StopReason,
			rec.InputTokens, rec.OutputTokens, rec.ReasoningTokens, rec.CachedTokens, rec.CacheWriteTokens, rec.TotalTokens,
			rec.CostUSD, rec.CostSource, rec.DurationMs, rec.CreatedAt.UTC().UnixMilli(),
		); err != nil {
			return fmt.Errorf("store: backfill usage record seq=%d: %w", rec.EventSeq, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit usage backfill tx: %w", err)
	}
	return nil
}

// QueryUsageSummary aggregates local usage_records in readDB for the requested local
// calendar window, optional harness filter, and optional project filter.
func (s *Store) QueryUsageSummary(ctx context.Context, params protocol.UsageSummaryParams, now time.Time) (protocol.UsageSummaryResult, error) {
	rng, err := protocol.NormalizeUsageRange(params.Range)
	if err != nil {
		return protocol.UsageSummaryResult{}, err
	}

	harnessFilter := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(string(params.Harness))))
	if harnessFilter != "" && !harnessFilter.Valid() {
		return protocol.UsageSummaryResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"invalid harness filter",
			map[string]any{"harness": string(params.Harness)},
		)
	}
	projectFilter := strings.TrimSpace(params.ProjectID)

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	offsetMin := params.TimezoneOffsetMinutes
	if offsetMin < -maxUsageTZOffsetMinutes {
		offsetMin = -maxUsageTZOffsetMinutes
	} else if offsetMin > maxUsageTZOffsetMinutes {
		offsetMin = maxUsageTZOffsetMinutes
	}
	loc := time.FixedZone("client", offsetMin*60)

	nowLocal := now.In(loc)
	todayStartLocal := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)

	var (
		fromPtr        *time.Time
		windowStartLoc time.Time
		hasFrom        bool
	)
	switch rng {
	case protocol.UsageRangeToday:
		windowStartLoc = todayStartLocal
		t := windowStartLoc.UTC()
		fromPtr = &t
		hasFrom = true
	case protocol.UsageRange7D:
		windowStartLoc = todayStartLocal.AddDate(0, 0, -6)
		t := windowStartLoc.UTC()
		fromPtr = &t
		hasFrom = true
	case protocol.UsageRange30D:
		windowStartLoc = todayStartLocal.AddDate(0, 0, -29)
		t := windowStartLoc.UTC()
		fromPtr = &t
		hasFrom = true
	case protocol.UsageRangeAll:
		fromPtr = nil
		hasFrom = false
	}

	var (
		query strings.Builder
		args  []any
	)
	query.WriteString(`
		SELECT u.session_id,
		       CASE WHEN COALESCE(s.project_id, '') != '' THEN s.project_id ELSE u.project_id END AS eff_project_id,
		       CASE WHEN COALESCE(p.name, '') != '' THEN p.name ELSE u.project_name END AS eff_project_name,
		       CASE WHEN COALESCE(s.title, '') != '' THEN s.title ELSE u.session_title END AS eff_session_title,
		       u.harness, u.model,
		       u.input_tokens, u.output_tokens, u.reasoning_tokens, u.cached_tokens, u.cache_write_tokens, u.total_tokens,
		       u.cost_usd, u.cost_source, u.created_at_ms
		FROM usage_records u
		LEFT JOIN sessions s ON s.id = u.session_id
		LEFT JOIN projects p ON p.id = CASE WHEN COALESCE(s.project_id, '') != '' THEN s.project_id ELSE u.project_id END
		WHERE u.created_at_ms <= ?
	`)
	args = append(args, now.UnixMilli())

	if hasFrom {
		query.WriteString(" AND u.created_at_ms >= ?")
		args = append(args, fromPtr.UnixMilli())
	}
	if harnessFilter != "" {
		query.WriteString(" AND u.harness = ?")
		args = append(args, string(harnessFilter))
	}
	if projectFilter != "" {
		query.WriteString(" AND (CASE WHEN COALESCE(s.project_id, '') != '' THEN s.project_id ELSE u.project_id END) = ?")
		args = append(args, projectFilter)
	}
	query.WriteString(" ORDER BY u.created_at_ms ASC, u.id ASC")

	rows, err := s.readDB.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return protocol.UsageSummaryResult{}, fmt.Errorf("store: query usage summary: %w", err)
	}
	defer func() { _ = rows.Close() }()

	type modelKey struct {
		model   string
		harness protocol.HarnessKind
	}
	type modelAcc struct {
		model            string
		harness          protocol.HarnessKind
		turns            int64
		sessions         map[string]struct{}
		inputTokens      int64
		outputTokens     int64
		reasoningTokens  int64
		cachedTokens     int64
		cacheWriteTokens int64
		totalTokens      int64
		costUSD          float64
		costSource       string
		lastUsedAt       time.Time
	}
	type harnessAcc struct {
		harness     protocol.HarnessKind
		turns       int64
		sessions    map[string]struct{}
		totalTokens int64
		costUSD     float64
	}
	type projectAcc struct {
		projectID   string
		projectName string
		turns       int64
		sessions    map[string]struct{}
		totalTokens int64
		costUSD     float64
	}
	type dailyAcc struct {
		date         string
		turns        int64
		inputTokens  int64
		outputTokens int64
		cachedTokens int64
		totalTokens  int64
		costUSD      float64
	}
	type sessionAcc struct {
		sessionID   string
		title       string
		projectID   string
		projectName string
		harness     protocol.HarnessKind
		model       string
		turns       int64
		totalTokens int64
		costUSD     float64
		costSource  string
		lastUsedAt  time.Time
	}

	var (
		totals           protocol.UsageTotals
		rawTotalCost     float64
		rawReportedCost  float64
		rawEstimatedCost float64
		totalCacheRead   int64
		totalCacheDenom  int64
		earliestDayLocal time.Time
		hasEarliestDay   bool
	)

	resolver := s.PricingResolver()

	allSessions := make(map[string]struct{})
	modelMap := make(map[modelKey]*modelAcc)
	harnessMap := make(map[protocol.HarnessKind]*harnessAcc)
	projectMap := make(map[string]*projectAcc)
	dailyMap := make(map[string]*dailyAcc)
	sessionMap := make(map[string]*sessionAcc)

	for rows.Next() {
		var (
			sessionID        string
			projectID        string
			projectName      string
			sessionTitle     string
			harnessStr       string
			model            string
			inputTokens      int64
			outputTokens     int64
			reasoningTokens  int64
			cachedTokens     int64
			cacheWriteTokens int64
			totalTokens      int64
			costUSD          float64
			costSource       string
			createdMs        int64
		)
		if err := rows.Scan(
			&sessionID, &projectID, &projectName, &sessionTitle,
			&harnessStr, &model,
			&inputTokens, &outputTokens, &reasoningTokens, &cachedTokens, &cacheWriteTokens, &totalTokens,
			&costUSD, &costSource, &createdMs,
		); err != nil {
			return protocol.UsageSummaryResult{}, fmt.Errorf("store: scan usage summary row: %w", err)
		}

		harness := protocol.HarnessKind(strings.ToLower(strings.TrimSpace(harnessStr)))
		model = strings.TrimSpace(model)
		projectID = strings.TrimSpace(projectID)
		projectName = strings.TrimSpace(projectName)
		sessionTitle = strings.TrimSpace(sessionTitle)
		inputTokens = clampNonNegativeInt64(inputTokens)
		outputTokens = clampNonNegativeInt64(outputTokens)
		reasoningTokens = clampNonNegativeInt64(reasoningTokens)
		cachedTokens = clampNonNegativeInt64(cachedTokens)
		cacheWriteTokens = clampNonNegativeInt64(cacheWriteTokens)
		totalTokens = clampNonNegativeInt64(totalTokens)
		costUSD = sanitizeCostUSD(costUSD)
		normSrc := normalizeUsageCostSource(costSource)
		if normSrc == "" {
			normSrc = protocol.UsageCostSourceUnknown
		}

		tokUsage := protocol.TokenUsage{
			InputTokens:      inputTokens,
			OutputTokens:     outputTokens,
			ReasoningTokens:  reasoningTokens,
			CachedTokens:     cachedTokens,
			CacheWriteTokens: cacheWriteTokens,
		}
		if totalTokens <= 0 {
			totalTokens = protocol.EffectiveTotalTokens(harness, tokUsage)
		}

		// Automatically recalculate non-reported rows using the active online/builtin
		// pricing resolver so historical unpriced or stale-estimated turns immediately
		// reflect current public model input/output/cache pricing while strictly
		// preserving harness-reported exact USD costs.
		if normSrc != protocol.UsageCostSourceReported &&
			(totalTokens > 0 || inputTokens > 0 || outputTokens > 0 || reasoningTokens > 0 || cachedTokens > 0 || cacheWriteTokens > 0) {
			if pricing, _, ok := protocol.LookupModelPricingWithResolver(model, resolver); ok {
				costUSD = protocol.CalculateTokenCost(harness, pricing, tokUsage)
				normSrc = protocol.UsageCostSourceEstimated
			}
		}

		createdAt := time.UnixMilli(createdMs).UTC()
		localTS := createdAt.In(loc)
		dayStartLocal := time.Date(localTS.Year(), localTS.Month(), localTS.Day(), 0, 0, 0, 0, loc)
		dayKey := dayStartLocal.Format("2006-01-02")
		if !hasEarliestDay || dayStartLocal.Before(earliestDayLocal) {
			earliestDayLocal = dayStartLocal
			hasEarliestDay = true
		}

		// Totals
		totals.Turns++
		if sessionID != "" {
			allSessions[sessionID] = struct{}{}
		}
		totals.InputTokens += inputTokens
		totals.OutputTokens += outputTokens
		totals.ReasoningTokens += reasoningTokens
		totals.CachedTokens += cachedTokens
		totals.CacheWriteTokens += cacheWriteTokens
		totals.TotalTokens += totalTokens
		rawTotalCost += costUSD

		switch normSrc {
		case protocol.UsageCostSourceReported:
			rawReportedCost += costUSD
		case protocol.UsageCostSourceEstimated:
			rawEstimatedCost += costUSD
		case protocol.UsageCostSourceUnknown:
			totals.UnpricedTurns++
		}

		uncachedIn, cacheRead, cacheWrite, _, _ := protocol.EffectiveTokenComponents(harness, tokUsage)
		totalCacheRead += cacheRead
		totalCacheDenom += uncachedIn + cacheRead + cacheWrite

		// ByModel
		mk := modelKey{model: model, harness: harness}
		ma, ok := modelMap[mk]
		if !ok {
			ma = &modelAcc{
				model:    model,
				harness:  harness,
				sessions: make(map[string]struct{}),
			}
			modelMap[mk] = ma
		}
		ma.turns++
		if sessionID != "" {
			ma.sessions[sessionID] = struct{}{}
		}
		ma.inputTokens += inputTokens
		ma.outputTokens += outputTokens
		ma.reasoningTokens += reasoningTokens
		ma.cachedTokens += cachedTokens
		ma.cacheWriteTokens += cacheWriteTokens
		ma.totalTokens += totalTokens
		ma.costUSD += costUSD
		ma.costSource = protocol.CombineCostSources(ma.costSource, normSrc)
		if createdAt.After(ma.lastUsedAt) {
			ma.lastUsedAt = createdAt
		}

		// ByHarness
		ha, ok := harnessMap[harness]
		if !ok {
			ha = &harnessAcc{
				harness:  harness,
				sessions: make(map[string]struct{}),
			}
			harnessMap[harness] = ha
		}
		ha.turns++
		if sessionID != "" {
			ha.sessions[sessionID] = struct{}{}
		}
		ha.totalTokens += totalTokens
		ha.costUSD += costUSD

		// ByProject
		pKey := "id:" + projectID
		if projectID == "" {
			pKey = "name:" + projectName
		}
		pa, ok := projectMap[pKey]
		if !ok {
			pa = &projectAcc{
				projectID:   projectID,
				projectName: projectName,
				sessions:    make(map[string]struct{}),
			}
			projectMap[pKey] = pa
		}
		if projectName != "" {
			pa.projectName = projectName
		}
		pa.turns++
		if sessionID != "" {
			pa.sessions[sessionID] = struct{}{}
		}
		pa.totalTokens += totalTokens
		pa.costUSD += costUSD

		// Daily
		da, ok := dailyMap[dayKey]
		if !ok {
			da = &dailyAcc{date: dayKey}
			dailyMap[dayKey] = da
		}
		da.turns++
		da.inputTokens += inputTokens
		da.outputTokens += outputTokens
		da.cachedTokens += cachedTokens
		da.totalTokens += totalTokens
		da.costUSD += costUSD

		// RecentSessions
		if sessionID != "" {
			sa, ok := sessionMap[sessionID]
			if !ok {
				sa = &sessionAcc{
					sessionID:   sessionID,
					title:       sessionTitle,
					projectID:   projectID,
					projectName: projectName,
					harness:     harness,
					model:       model,
					lastUsedAt:  createdAt,
				}
				sessionMap[sessionID] = sa
			}
			sa.turns++
			sa.totalTokens += totalTokens
			sa.costUSD += costUSD
			sa.costSource = protocol.CombineCostSources(sa.costSource, normSrc)
			if !createdAt.Before(sa.lastUsedAt) {
				sa.lastUsedAt = createdAt
				if harness != "" {
					sa.harness = harness
				}
				if model != "" {
					sa.model = model
				}
				if sessionTitle != "" {
					sa.title = sessionTitle
				}
				if projectID != "" {
					sa.projectID = projectID
				}
				if projectName != "" {
					sa.projectName = projectName
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return protocol.UsageSummaryResult{}, fmt.Errorf("store: iterate usage summary rows: %w", err)
	}

	totals.Sessions = int64(len(allSessions))
	totals.CostUSD = roundUsageCostUSD(rawTotalCost)
	totals.ReportedCostUSD = roundUsageCostUSD(rawReportedCost)
	totals.EstimatedCostUSD = roundUsageCostUSD(rawEstimatedCost)
	if totalCacheRead > 0 && totalCacheDenom > 0 {
		totals.CacheHitRate = clampUnitRatio(float64(totalCacheRead) / float64(totalCacheDenom))
	}

	// Build & sort ByModel
	byModel := make([]protocol.UsageModelBreakdown, 0, len(modelMap))
	for _, ma := range modelMap {
		item := protocol.UsageModelBreakdown{
			Model:            ma.model,
			Brand:            protocol.ResolveModelBrand(ma.model, "", "", ma.harness),
			Harness:          ma.harness,
			Turns:            ma.turns,
			Sessions:         int64(len(ma.sessions)),
			InputTokens:      ma.inputTokens,
			OutputTokens:     ma.outputTokens,
			ReasoningTokens:  ma.reasoningTokens,
			CachedTokens:     ma.cachedTokens,
			CacheWriteTokens: ma.cacheWriteTokens,
			TotalTokens:      ma.totalTokens,
			CostUSD:          roundUsageCostUSD(ma.costUSD),
			CostSource:       ma.costSource,
			LastUsedAt:       ma.lastUsedAt,
		}
		if item.CostSource == "" {
			item.CostSource = protocol.UsageCostSourceUnknown
		}
		if pricing, pricingSrc, ok := protocol.LookupModelPricingWithResolver(ma.model, resolver); ok {
			item.InputPricePerMTok = pricing.InputPerMTok
			item.OutputPricePerMTok = pricing.OutputPerMTok
			item.CacheReadPricePerMTok = pricing.CacheReadPerMTok
			item.CacheWritePricePerMTok = pricing.CacheWritePerMTok
			item.PricingSource = pricingSrc
		}
		if totals.TotalTokens > 0 {
			item.TokenShare = clampUnitRatio(float64(ma.totalTokens) / float64(totals.TotalTokens))
		}
		if rawTotalCost > 0 {
			item.CostShare = clampUnitRatio(ma.costUSD / rawTotalCost)
		}
		byModel = append(byModel, item)
	}
	sort.Slice(byModel, func(i, j int) bool {
		if byModel[i].CostUSD != byModel[j].CostUSD {
			return byModel[i].CostUSD > byModel[j].CostUSD
		}
		if byModel[i].TotalTokens != byModel[j].TotalTokens {
			return byModel[i].TotalTokens > byModel[j].TotalTokens
		}
		if byModel[i].Turns != byModel[j].Turns {
			return byModel[i].Turns > byModel[j].Turns
		}
		if byModel[i].Model != byModel[j].Model {
			return byModel[i].Model < byModel[j].Model
		}
		return byModel[i].Harness < byModel[j].Harness
	})

	// Build & sort ByHarness
	byHarness := make([]protocol.UsageHarnessBreakdown, 0, len(harnessMap))
	for _, ha := range harnessMap {
		item := protocol.UsageHarnessBreakdown{
			Harness:     ha.harness,
			Brand:       protocol.ResolveHarnessBrand(ha.harness),
			Turns:       ha.turns,
			Sessions:    int64(len(ha.sessions)),
			TotalTokens: ha.totalTokens,
			CostUSD:     roundUsageCostUSD(ha.costUSD),
		}
		if totals.TotalTokens > 0 {
			item.TokenShare = clampUnitRatio(float64(ha.totalTokens) / float64(totals.TotalTokens))
		}
		if rawTotalCost > 0 {
			item.CostShare = clampUnitRatio(ha.costUSD / rawTotalCost)
		}
		byHarness = append(byHarness, item)
	}
	sort.Slice(byHarness, func(i, j int) bool {
		if byHarness[i].CostUSD != byHarness[j].CostUSD {
			return byHarness[i].CostUSD > byHarness[j].CostUSD
		}
		if byHarness[i].TotalTokens != byHarness[j].TotalTokens {
			return byHarness[i].TotalTokens > byHarness[j].TotalTokens
		}
		return byHarness[i].Harness < byHarness[j].Harness
	})

	// Build & sort ByProject
	byProject := make([]protocol.UsageProjectBreakdown, 0, len(projectMap))
	for _, pa := range projectMap {
		name := pa.projectName
		if name == "" {
			name = pa.projectID
		}
		item := protocol.UsageProjectBreakdown{
			ProjectID:   pa.projectID,
			ProjectName: name,
			Turns:       pa.turns,
			Sessions:    int64(len(pa.sessions)),
			TotalTokens: pa.totalTokens,
			CostUSD:     roundUsageCostUSD(pa.costUSD),
		}
		if totals.TotalTokens > 0 {
			item.TokenShare = clampUnitRatio(float64(pa.totalTokens) / float64(totals.TotalTokens))
		}
		byProject = append(byProject, item)
	}
	sort.Slice(byProject, func(i, j int) bool {
		if byProject[i].CostUSD != byProject[j].CostUSD {
			return byProject[i].CostUSD > byProject[j].CostUSD
		}
		if byProject[i].TotalTokens != byProject[j].TotalTokens {
			return byProject[i].TotalTokens > byProject[j].TotalTokens
		}
		if byProject[i].ProjectName != byProject[j].ProjectName {
			return byProject[i].ProjectName < byProject[j].ProjectName
		}
		return byProject[i].ProjectID < byProject[j].ProjectID
	})

	// Build Daily series
	daily := make([]protocol.UsageDailyPoint, 0)
	appendDay := func(dayKey string) {
		if da, ok := dailyMap[dayKey]; ok {
			daily = append(daily, protocol.UsageDailyPoint{
				Date:         dayKey,
				Turns:        da.turns,
				InputTokens:  da.inputTokens,
				OutputTokens: da.outputTokens,
				CachedTokens: da.cachedTokens,
				TotalTokens:  da.totalTokens,
				CostUSD:      roundUsageCostUSD(da.costUSD),
			})
			return
		}
		daily = append(daily, protocol.UsageDailyPoint{Date: dayKey})
	}

	if hasFrom {
		for d := windowStartLoc; !d.After(todayStartLocal); d = d.AddDate(0, 0, 1) {
			appendDay(d.Format("2006-01-02"))
		}
	} else if hasEarliestDay {
		endDay := todayStartLocal
		if earliestDayLocal.After(endDay) {
			endDay = earliestDayLocal
		}
		spanDays := int(endDay.Sub(earliestDayLocal)/(24*time.Hour)) + 1
		if spanDays <= maxUsageAllDenseDays {
			for d := earliestDayLocal; !d.After(endDay); d = d.AddDate(0, 0, 1) {
				appendDay(d.Format("2006-01-02"))
			}
		} else {
			keys := make([]string, 0, len(dailyMap))
			for k := range dailyMap {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				appendDay(k)
			}
		}
	}

	// Build & sort RecentSessions
	recentSessions := make([]protocol.UsageRecentSession, 0, len(sessionMap))
	for _, sa := range sessionMap {
		item := protocol.UsageRecentSession{
			SessionID:   sa.sessionID,
			Title:       sa.title,
			ProjectID:   sa.projectID,
			ProjectName: sa.projectName,
			Harness:     sa.harness,
			Model:       sa.model,
			Brand:       protocol.ResolveModelBrand(sa.model, "", "", sa.harness),
			Turns:       sa.turns,
			TotalTokens: sa.totalTokens,
			CostUSD:     roundUsageCostUSD(sa.costUSD),
			CostSource:  sa.costSource,
			LastUsedAt:  sa.lastUsedAt,
		}
		if item.CostSource == "" {
			item.CostSource = protocol.UsageCostSourceUnknown
		}
		recentSessions = append(recentSessions, item)
	}
	sort.Slice(recentSessions, func(i, j int) bool {
		if !recentSessions[i].LastUsedAt.Equal(recentSessions[j].LastUsedAt) {
			return recentSessions[i].LastUsedAt.After(recentSessions[j].LastUsedAt)
		}
		if recentSessions[i].CostUSD != recentSessions[j].CostUSD {
			return recentSessions[i].CostUSD > recentSessions[j].CostUSD
		}
		if recentSessions[i].TotalTokens != recentSessions[j].TotalTokens {
			return recentSessions[i].TotalTokens > recentSessions[j].TotalTokens
		}
		return recentSessions[i].SessionID < recentSessions[j].SessionID
	})
	if len(recentSessions) > maxUsageRecentSessions {
		recentSessions = recentSessions[:maxUsageRecentSessions]
	}

	return protocol.UsageSummaryResult{
		Range:          rng,
		From:           fromPtr,
		To:             now,
		Totals:         totals,
		ByModel:        byModel,
		ByHarness:      byHarness,
		ByProject:      byProject,
		Daily:          daily,
		RecentSessions: recentSessions,
		PricingSource:  protocol.UsagePricingSourceBuiltin,
		GeneratedAt:    now,
	}, nil
}

func clampNonNegativeInt64(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

func sanitizeCostUSD(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func roundUsageCostUSD(v float64) float64 {
	v = sanitizeCostUSD(v)
	return math.Round(v*1_000_000) / 1_000_000
}

func clampUnitRatio(v float64) float64 {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func normalizeUsageCostSource(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case protocol.UsageCostSourceReported:
		return protocol.UsageCostSourceReported
	case protocol.UsageCostSourceEstimated:
		return protocol.UsageCostSourceEstimated
	case protocol.UsageCostSourceMixed:
		return protocol.UsageCostSourceMixed
	case protocol.UsageCostSourceUnknown:
		return protocol.UsageCostSourceUnknown
	default:
		return ""
	}
}
