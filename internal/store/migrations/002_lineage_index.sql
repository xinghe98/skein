CREATE INDEX IF NOT EXISTS idx_sessions_parent
    ON sessions(parent_session_id, archived, updated_at_ms DESC);
