-- Remote push notification device registrations (zero-telemetry E2EE relay push gateway).
CREATE TABLE IF NOT EXISTS push_devices (
    device_id                 TEXT PRIMARY KEY,
    paired_client_id          TEXT NOT NULL DEFAULT '',
    platform                  TEXT NOT NULL,
    alert_token               TEXT NOT NULL DEFAULT '',
    live_activity_token       TEXT NOT NULL DEFAULT '',
    live_activity_start_token TEXT NOT NULL DEFAULT '',
    environment               TEXT NOT NULL DEFAULT 'production',
    topic                     TEXT NOT NULL DEFAULT '',
    locale                    TEXT NOT NULL DEFAULT 'en-US',
    prefs_json                TEXT NOT NULL DEFAULT '{}',
    disabled                  INTEGER NOT NULL DEFAULT 0,
    last_error                TEXT NOT NULL DEFAULT '',
    last_push_at_ms           INTEGER NOT NULL DEFAULT 0,
    created_at_ms             INTEGER NOT NULL,
    updated_at_ms             INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_push_devices_paired_client
    ON push_devices(paired_client_id);
