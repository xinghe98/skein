-- Persist distinct harnesses used across a session's turns and spawned subagents
-- so Desktop and Mobile sidebars can render stacked harness mini-icons with the
-- main session's harness icon always first.
ALTER TABLE sessions ADD COLUMN used_harnesses_json TEXT NOT NULL DEFAULT '';
