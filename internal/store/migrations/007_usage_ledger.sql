-- Durable local usage ledger for Skein turn token/cost analytics.
-- Intentionally omits foreign-key ON DELETE CASCADE so deleting a session or
-- project never wipes historical local usage statistics.

CREATE TABLE IF NOT EXISTS usage_records (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    event_seq          INTEGER UNIQUE,
    session_id         TEXT NOT NULL,
    turn_id            TEXT NOT NULL DEFAULT '',
    project_id         TEXT NOT NULL DEFAULT '',
    project_name       TEXT NOT NULL DEFAULT '',
    session_title      TEXT NOT NULL DEFAULT '',
    harness            TEXT NOT NULL DEFAULT '',
    model              TEXT NOT NULL DEFAULT '',
    stop_reason        TEXT NOT NULL DEFAULT '',
    input_tokens       INTEGER NOT NULL DEFAULT 0,
    output_tokens      INTEGER NOT NULL DEFAULT 0,
    reasoning_tokens   INTEGER NOT NULL DEFAULT 0,
    cached_tokens      INTEGER NOT NULL DEFAULT 0,
    cache_write_tokens INTEGER NOT NULL DEFAULT 0,
    total_tokens       INTEGER NOT NULL DEFAULT 0,
    cost_usd           REAL NOT NULL DEFAULT 0,
    cost_source        TEXT NOT NULL DEFAULT 'unknown',
    duration_ms        INTEGER NOT NULL DEFAULT 0,
    created_at_ms      INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_usage_records_created
    ON usage_records(created_at_ms DESC);

CREATE INDEX IF NOT EXISTS idx_usage_records_model
    ON usage_records(model, harness, created_at_ms DESC);

CREATE INDEX IF NOT EXISTS idx_usage_records_project
    ON usage_records(project_id, created_at_ms DESC);

CREATE INDEX IF NOT EXISTS idx_usage_records_session
    ON usage_records(session_id, created_at_ms DESC);
