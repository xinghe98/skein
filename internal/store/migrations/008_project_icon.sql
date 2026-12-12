-- Project logo icon cache metadata (populated lazily when a project session starts).
ALTER TABLE projects ADD COLUMN icon_png_base64 TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN icon_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN icon_source TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN icon_source_mtime_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN icon_probed_at_ms INTEGER NOT NULL DEFAULT 0;
