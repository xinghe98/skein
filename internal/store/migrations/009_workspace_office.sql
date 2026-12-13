-- Workspace kind (git | folder).
ALTER TABLE projects ADD COLUMN workspace_kind TEXT NOT NULL DEFAULT 'git';
