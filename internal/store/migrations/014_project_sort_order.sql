-- Persist user-defined manual project ordering in the sidebar ("projects" grouping mode)
-- across restarts and synced Desktop/Mobile clients.
-- 0 means "not manually positioned yet" (falls back deterministically);
-- positive 1-based integers (1, 2, 3, ...) encode explicit manual rank.
ALTER TABLE projects ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;
