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

const (
	maxPushDeviceIDLen = 256
	maxPushTokenLen    = 4096
	maxPushErrorLen    = 512
)

// StoredPushDevice holds full daemon-internal push registration metadata including
// raw APNs/FCM tokens. Raw tokens MUST NEVER leave the daemon via RPC responses;
// always convert with ToProtocolRecord before returning over JSON-RPC.
type StoredPushDevice struct {
	DeviceID               string
	PairedClientID         string
	Platform               protocol.PushPlatform
	AlertToken             string
	LiveActivityToken      string
	LiveActivityStartToken string
	Environment            protocol.PushEnvironment
	Topic                  string
	Locale                 string
	Prefs                  protocol.PushPreferences
	Disabled               bool
	LastError              string
	LastPushAt             *time.Time
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// ToProtocolRecord returns a sanitized protocol.PushDeviceRecord with all raw
// push tokens stripped and replaced by boolean presence flags.
func (d StoredPushDevice) ToProtocolRecord() protocol.PushDeviceRecord {
	var lastPush *time.Time
	if d.LastPushAt != nil {
		cp := *d.LastPushAt
		lastPush = &cp
	}
	return protocol.PushDeviceRecord{
		DeviceID:                  d.DeviceID,
		PairedClientID:            d.PairedClientID,
		Platform:                  d.Platform,
		Environment:               d.Environment,
		Topic:                     d.Topic,
		Locale:                    d.Locale,
		Prefs:                     d.Prefs,
		HasAlertToken:             strings.TrimSpace(d.AlertToken) != "",
		HasLiveActivityToken:      strings.TrimSpace(d.LiveActivityToken) != "",
		HasLiveActivityStartToken: strings.TrimSpace(d.LiveActivityStartToken) != "",
		UpdatedAt:                 d.UpdatedAt,
		LastPushAt:                lastPush,
		LastError:                 d.LastError,
	}
}

func mergePushToken(existing, incoming string) (val string, replacedWithNonEmpty bool, err error) {
	trimmed := strings.TrimSpace(incoming)
	if trimmed == "" {
		return existing, false, nil
	}
	if trimmed == "-" {
		return "", false, nil
	}
	if len(trimmed) > maxPushTokenLen {
		return "", false, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "push token exceeds maximum length", nil)
	}
	return trimmed, true, nil
}

// UpsertPushDevice creates or updates a mobile push device registration.
// Omitted (empty) token fields preserve existing tokens on update; passing "-"
// explicitly clears a specific token. At least one non-empty token must exist
// across the merged device state.
func (s *Store) UpsertPushDevice(ctx context.Context, pairedClientID string, params protocol.RegisterPushDeviceParams) (protocol.PushDeviceRecord, error) {
	deviceID := strings.TrimSpace(params.DeviceID)
	if deviceID == "" || len(deviceID) > maxPushDeviceIDLen {
		return protocol.PushDeviceRecord{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"device_id is required and must be <= 256 chars",
			nil,
		)
	}

	platform := protocol.PushPlatform(strings.ToLower(strings.TrimSpace(string(params.Platform))))
	if !platform.Valid() {
		return protocol.PushDeviceRecord{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid push platform %q (allowed: apns, fcm)", params.Platform),
			map[string]any{"platform": string(params.Platform)},
		)
	}

	incomingEnv := protocol.PushEnvironment(strings.ToLower(strings.TrimSpace(string(params.Environment))))
	if incomingEnv != "" && !incomingEnv.Valid() {
		return protocol.PushDeviceRecord{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid push environment %q (allowed: production, sandbox)", params.Environment),
			map[string]any{"environment": string(params.Environment)},
		)
	}

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return protocol.PushDeviceRecord{}, fmt.Errorf("store: begin upsert push device tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		existing       StoredPushDevice
		hasExisting    bool
		existingEnv    string
		existingPrefs  string
		disabledInt    int
		lastPushAtMs   int64
		createdAtMs    int64
		updatedAtMs    int64
	)
	err = tx.QueryRowContext(ctx, `
		SELECT device_id, paired_client_id, platform, alert_token, live_activity_token,
		       live_activity_start_token, environment, topic, locale, prefs_json,
		       disabled, last_error, last_push_at_ms, created_at_ms, updated_at_ms
		FROM push_devices
		WHERE device_id = ?
	`, deviceID).Scan(
		&existing.DeviceID, &existing.PairedClientID, &existing.Platform,
		&existing.AlertToken, &existing.LiveActivityToken, &existing.LiveActivityStartToken,
		&existingEnv, &existing.Topic, &existing.Locale, &existingPrefs,
		&disabledInt, &existing.LastError, &lastPushAtMs, &createdAtMs, &updatedAtMs,
	)
	if err == nil {
		hasExisting = true
		existing.Environment = protocol.PushEnvironment(existingEnv)
		existing.Prefs = decodePushPreferences(existingPrefs)
		existing.Disabled = disabledInt != 0
		if lastPushAtMs > 0 {
			t := time.UnixMilli(lastPushAtMs).UTC()
			existing.LastPushAt = &t
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return protocol.PushDeviceRecord{}, fmt.Errorf("store: load existing push device %q: %w", deviceID, err)
	}

	alertToken, alertUpdated, err := mergePushToken(existing.AlertToken, params.Token)
	if err != nil {
		return protocol.PushDeviceRecord{}, err
	}
	liveToken, liveUpdated, err := mergePushToken(existing.LiveActivityToken, params.LiveActivityToken)
	if err != nil {
		return protocol.PushDeviceRecord{}, err
	}
	liveStartToken, liveStartUpdated, err := mergePushToken(existing.LiveActivityStartToken, params.LiveActivityStartToken)
	if err != nil {
		return protocol.PushDeviceRecord{}, err
	}

	if alertToken == "" && liveToken == "" && liveStartToken == "" {
		return protocol.PushDeviceRecord{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"at least one push token (token, live_activity_token, or live_activity_start_token) is required",
			nil,
		)
	}

	resolvedClientID := strings.TrimSpace(pairedClientID)
	if resolvedClientID == "" && hasExisting {
		resolvedClientID = existing.PairedClientID
	}

	env := incomingEnv
	if env == "" {
		if hasExisting && existing.Environment.Valid() {
			env = existing.Environment
		} else {
			env = protocol.PushEnvProduction
		}
	}

	topic := strings.TrimSpace(params.Topic)
	if topic == "" && hasExisting {
		topic = existing.Topic
	}

	locale := strings.TrimSpace(params.Locale)
	if locale == "" {
		if hasExisting && strings.TrimSpace(existing.Locale) != "" {
			locale = existing.Locale
		} else {
			locale = "en-US"
		}
	}

	prefs := protocol.DefaultPushPreferences()
	if params.Prefs != nil {
		prefs = *params.Prefs
	} else if hasExisting {
		prefs = existing.Prefs
	}
	prefsBytes, err := json.Marshal(prefs)
	if err != nil {
		return protocol.PushDeviceRecord{}, fmt.Errorf("store: marshal push prefs: %w", err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	nowMs := now.UnixMilli()
	if !hasExisting || createdAtMs <= 0 {
		createdAtMs = nowMs
	}

	lastErr := existing.LastError
	if !hasExisting || alertUpdated || liveUpdated || liveStartUpdated {
		lastErr = ""
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO push_devices (
			device_id, paired_client_id, platform, alert_token, live_activity_token,
			live_activity_start_token, environment, topic, locale, prefs_json,
			disabled, last_error, last_push_at_ms, created_at_ms, updated_at_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			paired_client_id          = excluded.paired_client_id,
			platform                  = excluded.platform,
			alert_token               = excluded.alert_token,
			live_activity_token       = excluded.live_activity_token,
			live_activity_start_token = excluded.live_activity_start_token,
			environment               = excluded.environment,
			topic                     = excluded.topic,
			locale                    = excluded.locale,
			prefs_json                = excluded.prefs_json,
			disabled                  = 0,
			last_error                = excluded.last_error,
			updated_at_ms             = excluded.updated_at_ms
	`,
		deviceID, resolvedClientID, string(platform), alertToken, liveToken,
		liveStartToken, string(env), topic, locale, string(prefsBytes),
		lastErr, lastPushAtMs, createdAtMs, nowMs,
	)
	if err != nil {
		return protocol.PushDeviceRecord{}, fmt.Errorf("store: upsert push device %q: %w", deviceID, err)
	}

	if err := tx.Commit(); err != nil {
		return protocol.PushDeviceRecord{}, fmt.Errorf("store: commit upsert push device %q: %w", deviceID, err)
	}

	stored := StoredPushDevice{
		DeviceID:               deviceID,
		PairedClientID:         resolvedClientID,
		Platform:               platform,
		AlertToken:             alertToken,
		LiveActivityToken:      liveToken,
		LiveActivityStartToken: liveStartToken,
		Environment:            env,
		Topic:                  topic,
		Locale:                 locale,
		Prefs:                  prefs,
		Disabled:               false,
		LastError:              lastErr,
		LastPushAt:             existing.LastPushAt,
		CreatedAt:              time.UnixMilli(createdAtMs).UTC(),
		UpdatedAt:              now,
	}
	return stored.ToProtocolRecord(), nil
}

// DeletePushDevice removes a registered push device by deviceID (idempotent).
func (s *Store) DeletePushDevice(ctx context.Context, deviceID string) error {
	trimmed := strings.TrimSpace(deviceID)
	if trimmed == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "device_id is required", nil)
	}
	if _, err := s.writeDB.ExecContext(ctx, "DELETE FROM push_devices WHERE device_id = ?", trimmed); err != nil {
		return fmt.Errorf("store: delete push device %q: %w", trimmed, err)
	}
	return nil
}

// DeletePushDevicesByPairedClient deletes all push devices bound to pairedClientID.
// A blank pairedClientID is a no-op so unbound registrations are never wiped accidentally.
func (s *Store) DeletePushDevicesByPairedClient(ctx context.Context, pairedClientID string) error {
	trimmed := strings.TrimSpace(pairedClientID)
	if trimmed == "" {
		return nil
	}
	if _, err := s.writeDB.ExecContext(ctx, "DELETE FROM push_devices WHERE paired_client_id = ?", trimmed); err != nil {
		return fmt.Errorf("store: delete push devices for paired_client %q: %w", trimmed, err)
	}
	return nil
}

// ListPushDevices returns all persisted push devices ordered newest updated first.
func (s *Store) ListPushDevices(ctx context.Context) ([]StoredPushDevice, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT device_id, paired_client_id, platform, alert_token, live_activity_token,
		       live_activity_start_token, environment, topic, locale, prefs_json,
		       disabled, last_error, last_push_at_ms, created_at_ms, updated_at_ms
		FROM push_devices
		ORDER BY updated_at_ms DESC, device_id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list push devices: %w", err)
	}
	defer rows.Close()

	out := []StoredPushDevice{}
	for rows.Next() {
		var (
			d            StoredPushDevice
			plat         string
			env          string
			prefsJSON    string
			disabledInt  int
			lastPushAtMs int64
			createdAtMs  int64
			updatedAtMs  int64
		)
		if err := rows.Scan(
			&d.DeviceID, &d.PairedClientID, &plat, &d.AlertToken, &d.LiveActivityToken,
			&d.LiveActivityStartToken, &env, &d.Topic, &d.Locale, &prefsJSON,
			&disabledInt, &d.LastError, &lastPushAtMs, &createdAtMs, &updatedAtMs,
		); err != nil {
			return nil, fmt.Errorf("store: scan push device: %w", err)
		}
		d.Platform = protocol.PushPlatform(plat)
		d.Environment = protocol.PushEnvironment(env)
		d.Prefs = decodePushPreferences(prefsJSON)
		d.Disabled = disabledInt != 0
		if lastPushAtMs > 0 {
			t := time.UnixMilli(lastPushAtMs).UTC()
			d.LastPushAt = &t
		}
		d.CreatedAt = time.UnixMilli(createdAtMs).UTC()
		d.UpdatedAt = time.UnixMilli(updatedAtMs).UTC()
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate push devices: %w", err)
	}
	return out, nil
}

// RecordPushDelivery records the outcome of a push delivery attempt for deviceID.
// When lastErr is empty, last_push_at_ms is updated and last_error is cleared.
// When lastErr is non-empty, last_error is recorded while preserving last_push_at_ms.
func (s *Store) RecordPushDelivery(ctx context.Context, deviceID string, sentAt time.Time, lastErr string) error {
	trimmedID := strings.TrimSpace(deviceID)
	if trimmedID == "" {
		return nil
	}
	errMsg := truncatePushError(lastErr)
	if errMsg == "" {
		if sentAt.IsZero() {
			sentAt = time.Now().UTC()
		}
		_, err := s.writeDB.ExecContext(ctx, `
			UPDATE push_devices
			SET last_push_at_ms = ?, last_error = ''
			WHERE device_id = ?
		`, sentAt.UTC().UnixMilli(), trimmedID)
		if err != nil {
			return fmt.Errorf("store: record push delivery success %q: %w", trimmedID, err)
		}
		return nil
	}
	_, err := s.writeDB.ExecContext(ctx, `
		UPDATE push_devices
		SET last_error = ?
		WHERE device_id = ?
	`, errMsg, trimmedID)
	if err != nil {
		return fmt.Errorf("store: record push delivery error %q: %w", trimmedID, err)
	}
	return nil
}

// ClearInvalidPushToken clears whichever token column on deviceID matches token,
// records reason in last_error, and disables the device if no valid tokens remain.
func (s *Store) ClearInvalidPushToken(ctx context.Context, deviceID string, token string, reason string) error {
	trimmedID := strings.TrimSpace(deviceID)
	trimmedTok := strings.TrimSpace(token)
	if trimmedID == "" || trimmedTok == "" {
		return nil
	}

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin clear invalid push token tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var alertTok, liveTok, liveStartTok string
	err = tx.QueryRowContext(ctx, `
		SELECT alert_token, live_activity_token, live_activity_start_token
		FROM push_devices
		WHERE device_id = ?
	`, trimmedID).Scan(&alertTok, &liveTok, &liveStartTok)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: load push tokens for %q: %w", trimmedID, err)
	}

	if alertTok == trimmedTok {
		alertTok = ""
	}
	if liveTok == trimmedTok {
		liveTok = ""
	}
	if liveStartTok == trimmedTok {
		liveStartTok = ""
	}

	disabled := 0
	if alertTok == "" && liveTok == "" && liveStartTok == "" {
		disabled = 1
	}

	nowMs := time.Now().UTC().UnixMilli()
	if _, err := tx.ExecContext(ctx, `
		UPDATE push_devices
		SET alert_token = ?,
		    live_activity_token = ?,
		    live_activity_start_token = ?,
		    disabled = ?,
		    last_error = ?,
		    updated_at_ms = ?
		WHERE device_id = ?
	`, alertTok, liveTok, liveStartTok, disabled, truncatePushError(reason), nowMs, trimmedID); err != nil {
		return fmt.Errorf("store: clear invalid push token %q: %w", trimmedID, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit clear invalid push token %q: %w", trimmedID, err)
	}
	return nil
}

func decodePushPreferences(raw string) protocol.PushPreferences {
	prefs := protocol.DefaultPushPreferences()
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return prefs
	}
	_ = json.Unmarshal([]byte(trimmed), &prefs)
	return prefs
}

func truncatePushError(reason string) string {
	trimmed := strings.TrimSpace(reason)
	if len(trimmed) <= maxPushErrorLen {
		return trimmed
	}
	return trimmed[:maxPushErrorLen]
}
