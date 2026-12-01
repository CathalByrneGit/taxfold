-- 0002_mappings: a person's own file formats (ingest.Mapping as JSON),
-- each saved against the header signature of the file it was checked on.
CREATE TABLE mappings (
    name       TEXT PRIMARY KEY,
    signature  TEXT NOT NULL,
    spec       TEXT NOT NULL,
    created_at TEXT NOT NULL
);
