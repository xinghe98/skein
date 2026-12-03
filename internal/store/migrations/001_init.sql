CREATE TABLE IF NOT EXISTS schema_migrations (
    version       INTEGER PRIMARY KEY,
    applied_at_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS projects (
    id             TEXT PRIMARY KEY,
    host_id        TEXT NOT NULL,
    name           TEXT NOT NULL,
    root_path      TEXT NOT NULL UNIQUE,
    default_branch TEXT NOT NULL DEFAULT 'main',
    created_at_ms  INTEGER NOT NULL,
    updated_at_ms  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS worktrees (
    id            TEXT PRIMARY KEY,
    project_id    TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    path          TEXT NOT NULL UNIQUE,
    branch        TEXT NOT NULL,
    base_branch   TEXT NOT NULL DEFAULT '',
    head_commit   TEXT NOT NULL DEFAULT '',
    additions     INTEGER NOT NULL DEFAULT 0,
    deletions     INTEGER NOT NULL DEFAULT 0,
    changed_files INTEGER NOT NULL DEFAULT 0,
    is_main       INTEGER NOT NULL DEFAULT 0,
    dirty         INTEGER NOT NULL DEFAULT 0,
    updated_at_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
    id                    TEXT PRIMARY KEY,
    project_id            TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    worktree_id           TEXT NOT NULL,
    host_id               TEXT NOT NULL,
    parent_session_id     TEXT NOT NULL DEFAULT '',
    title                 TEXT NOT NULL,
    harness               TEXT NOT NULL,
    model                 TEXT NOT NULL DEFAULT '',
    access_mode           TEXT NOT NULL DEFAULT 'ask',
    status                TEXT NOT NULL DEFAULT 'idle',
    capabilities_json     TEXT NOT NULL DEFAULT '{}',
    resume_token          TEXT NOT NULL DEFAULT '',
    last_seq              INTEGER NOT NULL DEFAULT 0,
    session_seq           INTEGER NOT NULL DEFAULT 0,
    unread_approvals      INTEGER NOT NULL DEFAULT 0,
    additions             INTEGER NOT NULL DEFAULT 0,
    deletions             INTEGER NOT NULL DEFAULT 0,
    summary               TEXT NOT NULL DEFAULT '',
    active_tool           TEXT NOT NULL DEFAULT '',
    pending_approval_json TEXT NOT NULL DEFAULT '',
    archived              INTEGER NOT NULL DEFAULT 0,
    created_at_ms         INTEGER NOT NULL,
    updated_at_ms         INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sessions_project_updated
    ON sessions(project_id, archived, updated_at_ms DESC);

-- 全局单调递增事件日志：seq 为跨会话全局游标，支撑断线重连 after_seq 零漏帧追赶
CREATE TABLE IF NOT EXISTS session_events (
    seq           INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id    TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    session_seq   INTEGER NOT NULL,
    turn_id       TEXT NOT NULL DEFAULT '',
    event_type    TEXT NOT NULL,
    payload_json  TEXT NOT NULL,
    created_at_ms INTEGER NOT NULL,
    UNIQUE(session_id, session_seq)
);

CREATE INDEX IF NOT EXISTS idx_session_events_session_seq
    ON session_events(session_id, seq ASC);

-- 结构化会话/项目记忆表（由后端独占维护，不污染前端层）
CREATE TABLE IF NOT EXISTS session_memories (
    id            TEXT PRIMARY KEY,
    project_id    TEXT NOT NULL,
    session_id    TEXT NOT NULL DEFAULT '',
    scope         TEXT NOT NULL, -- 'project' | 'session' | 'preference'
    mem_key       TEXT NOT NULL,
    content       TEXT NOT NULL,
    tags_json     TEXT NOT NULL DEFAULT '[]',
    updated_at_ms INTEGER NOT NULL,
    UNIQUE(project_id, session_id, scope, mem_key)
);

-- 远端配对签发的设备令牌表（存 SHA-256 令牌摘要，不落盘明文 Token）
CREATE TABLE IF NOT EXISTS paired_clients (
    id               TEXT PRIMARY KEY,
    client_name      TEXT NOT NULL,
    client_platform  TEXT NOT NULL,
    token_sha256_hex TEXT NOT NULL UNIQUE,
    issued_at_ms     INTEGER NOT NULL,
    last_seen_at_ms  INTEGER NOT NULL,
    revoked          INTEGER NOT NULL DEFAULT 0
);
