-- Peer collaboration message bus, advisory path claims, and host/project policy overrides.

CREATE TABLE IF NOT EXISTS peer_messages (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL,
    from_session_id TEXT NOT NULL,
    to_session_id   TEXT NOT NULL DEFAULT '',
    kind            TEXT NOT NULL DEFAULT 'info',
    reply_to_id     TEXT NOT NULL DEFAULT '',
    body            TEXT NOT NULL,
    artifacts_json  TEXT NOT NULL DEFAULT '[]',
    hop_depth       INTEGER NOT NULL DEFAULT 0,
    delivered_seq   INTEGER NOT NULL DEFAULT 0,
    read_at_ms      INTEGER NOT NULL DEFAULT 0,
    created_at_ms   INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_peer_messages_project_to_read_created
    ON peer_messages(project_id, to_session_id, read_at_ms, created_at_ms DESC);

CREATE INDEX IF NOT EXISTS idx_peer_messages_project_created
    ON peer_messages(project_id, created_at_ms DESC);

CREATE INDEX IF NOT EXISTS idx_peer_messages_reply_to
    ON peer_messages(reply_to_id);

CREATE TABLE IF NOT EXISTS peer_claims (
    id            TEXT PRIMARY KEY,
    project_id    TEXT NOT NULL,
    session_id    TEXT NOT NULL,
    path_glob     TEXT NOT NULL,
    note          TEXT NOT NULL DEFAULT '',
    created_at_ms INTEGER NOT NULL,
    UNIQUE(project_id, session_id, path_glob)
);

CREATE INDEX IF NOT EXISTS idx_peer_claims_project_session
    ON peer_claims(project_id, session_id, created_at_ms ASC);

CREATE TABLE IF NOT EXISTS peer_policies (
    project_id    TEXT PRIMARY KEY,
    policy_json   TEXT NOT NULL,
    updated_at_ms INTEGER NOT NULL
);
