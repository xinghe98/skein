-- Persist per-session pinned preference so pinned threads stay at the top across all clients and restarts.
ALTER TABLE sessions ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0;
