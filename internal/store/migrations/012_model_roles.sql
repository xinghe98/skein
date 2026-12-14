-- Persist session model role, ephemeral subagent lifecycle flag, last-turn harness provenance,
-- and host-level model role routing configuration.
ALTER TABLE sessions ADD COLUMN role TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN ephemeral INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN last_turn_harness TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS model_roles_config (
    scope         TEXT PRIMARY KEY,
    roles_json    TEXT NOT NULL,
    updated_at_ms INTEGER NOT NULL
);
