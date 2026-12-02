-- 0004_suggested_edits: who suggested a queued or applied change, and why.
-- Empty suggested_by means the person queued it themselves; "llm:<model>"
-- means a model suggested it (AGENTS.md #8). Applying is always the person's.
ALTER TABLE queue ADD COLUMN suggested_by TEXT NOT NULL DEFAULT '';
ALTER TABLE queue ADD COLUMN reason TEXT NOT NULL DEFAULT '';
ALTER TABLE history ADD COLUMN suggested_by TEXT NOT NULL DEFAULT '';
ALTER TABLE history ADD COLUMN reason TEXT NOT NULL DEFAULT '';
