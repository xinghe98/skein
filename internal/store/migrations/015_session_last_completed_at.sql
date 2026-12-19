-- Persist the timestamp of the last completed turn on each session so Desktop and Mobile
-- sidebars can display accurate elapsed time since completion even after metadata edits
-- (rename, model/access-mode changes, etc.).
ALTER TABLE sessions ADD COLUMN last_completed_at_ms INTEGER NOT NULL DEFAULT 0;
