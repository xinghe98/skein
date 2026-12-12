-- Workspace kind (git | folder) and office/code profile preference.
ALTER TABLE projects ADD COLUMN workspace_kind TEXT NOT NULL DEFAULT 'git';
ALTER TABLE projects ADD COLUMN workspace_profile TEXT NOT NULL DEFAULT 'auto';
