package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

// GetModelRoles fetches persisted model role mappings for scope ("" for host-level) via readDB.
// Returns (roles, found, err) where found == false indicates no runtime override has been stored yet.
func (s *Store) GetModelRoles(ctx context.Context, scope string) (map[string]protocol.ModelRoleConfig, bool, error) {
	scope = strings.TrimSpace(scope)
	var rolesJSON string
	err := s.readDB.QueryRowContext(ctx, `
		SELECT roles_json
		FROM model_roles_config
		WHERE scope = ?
	`, scope).Scan(&rolesJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: get model roles %q: %w", scope, err)
	}

	raw := make(map[string]protocol.ModelRoleConfig)
	if strings.TrimSpace(rolesJSON) != "" {
		if err := json.Unmarshal([]byte(rolesJSON), &raw); err != nil {
			return nil, false, fmt.Errorf("store: decode model roles %q: %w", scope, err)
		}
	}
	out := protocol.NormalizeRoleConfigMap(raw)
	return out, true, nil
}

// UpsertModelRoles validates and atomically replaces persisted model role mappings for scope
// ("" for host-level) via writeDB.
func (s *Store) UpsertModelRoles(ctx context.Context, scope string, roles map[string]protocol.ModelRoleConfig) error {
	scope = strings.TrimSpace(scope)
	// First validate every caller-supplied key/config before canonical alias collapse so invalid names fail fast.
	for rawName, rc := range roles {
		name := protocol.NormalizeRoleName(rawName)
		if err := rc.Validate(name); err != nil {
			return err
		}
	}
	canonical := protocol.NormalizeRoleConfigMap(roles)
	clean := make(map[string]protocol.ModelRoleConfig, len(canonical))
	customCount := 0
	for name, norm := range canonical {
		if !protocol.IsBuiltinRole(name) {
			customCount++
		}
		// Omit empty built-in slots from persisted map while keeping an explicit empty map row
		// so clearing all roles overrides config.toml defaults cleanly.
		if protocol.IsBuiltinRole(name) && !norm.HasTarget() && norm.When == "" && norm.AccessMode == "" && norm.Ephemeral == nil && len(norm.Fallback) == 0 {
			continue
		}
		clean[name] = norm
	}
	if customCount > protocol.MaxCustomRoles {
		return protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("custom model roles count %d exceeds maximum %d", customCount, protocol.MaxCustomRoles),
			map[string]any{"count": customCount, "max": protocol.MaxCustomRoles},
		)
	}

	rolesBytes, err := json.Marshal(clean)
	if err != nil {
		return fmt.Errorf("store: marshal model roles %q: %w", scope, err)
	}
	updatedMs := time.Now().UTC().UnixMilli()

	_, err = s.writeDB.ExecContext(ctx, `
		INSERT INTO model_roles_config (scope, roles_json, updated_at_ms)
		VALUES (?, ?, ?)
		ON CONFLICT(scope) DO UPDATE SET
			roles_json    = excluded.roles_json,
			updated_at_ms = excluded.updated_at_ms
	`, scope, string(rolesBytes), updatedMs)
	if err != nil {
		return fmt.Errorf("store: upsert model roles %q: %w", scope, err)
	}
	return nil
}

// backfillLastTurnHarness populates sessions.last_turn_harness once for existing sessions
// that already have recorded events (last_seq > 0) after upgrading to schema v12.
func backfillLastTurnHarness(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `
		SELECT id, harness
		FROM sessions
		WHERE last_turn_harness = '' AND last_seq > 0
	`)
	if err != nil {
		return fmt.Errorf("store: query sessions for last_turn_harness backfill: %w", err)
	}

	type item struct {
		id      string
		harness string
	}
	var todo []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.harness); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: scan session for last_turn_harness backfill: %w", err)
		}
		todo = append(todo, it)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("store: iterate sessions for last_turn_harness backfill: %w", err)
	}
	_ = rows.Close()

	if len(todo) == 0 {
		return nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin last_turn_harness backfill tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, it := range todo {
		resolved := strings.TrimSpace(it.harness)
		var payloadJSON string
		qErr := tx.QueryRowContext(ctx, `
			SELECT payload_json
			FROM session_events
			WHERE session_id = ? AND event_type IN (?, ?)
			ORDER BY seq DESC
			LIMIT 1
		`, it.id, string(protocol.EventTurnCompleted), string(protocol.EventTurnStarted)).Scan(&payloadJSON)
		if qErr == nil && strings.TrimSpace(payloadJSON) != "" {
			var probe struct {
				Harness string `json:"harness"`
			}
			if json.Unmarshal([]byte(payloadJSON), &probe) == nil && strings.TrimSpace(probe.Harness) != "" {
				resolved = strings.TrimSpace(probe.Harness)
			}
		}
		if resolved == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE sessions
			SET last_turn_harness = ?
			WHERE id = ? AND last_turn_harness = ''
		`, resolved, it.id); err != nil {
			return fmt.Errorf("store: backfill last_turn_harness for %q: %w", it.id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit last_turn_harness backfill tx: %w", err)
	}
	return nil
}
