-- 0001_init: first SQLite schema for a taxfold profile.
-- Shipped migrations are never edited; add a new numbered file instead.
-- Enums (kind, side, class) are TEXT validated in Go, not CHECKs.
-- Money is INTEGER minor units plus a TEXT ISO 4217 currency.

-- One row per imported file. The bytes stay on disk in blobs/<hash>.
CREATE TABLE files (
    hash        TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    profile     TEXT NOT NULL,
    imported_at TEXT NOT NULL,
    records     INTEGER NOT NULL,
    trades      INTEGER NOT NULL
);

-- The parsed row as imported. Never updated.
CREATE TABLE records (
    id                TEXT PRIMARY KEY,
    file_hash         TEXT NOT NULL REFERENCES files(hash),
    row               INTEGER NOT NULL,
    profile           TEXT NOT NULL,
    institution       TEXT NOT NULL,
    account           TEXT NOT NULL,
    date              TEXT NOT NULL,
    amount_minor      INTEGER NOT NULL,
    amount_currency   TEXT NOT NULL,
    description       TEXT NOT NULL,
    withheld_minor    INTEGER NOT NULL,
    withheld_currency TEXT NOT NULL
);
CREATE INDEX records_file ON records(file_hash);

-- Classification history. Version 1 comes from the import; each human
-- correction adds a version. Rule suggestions refresh the latest version
-- while no human has set it (KindBy "user" or "profile" is never touched).
CREATE TABLE record_versions (
    record_id TEXT NOT NULL REFERENCES records(id),
    version   INTEGER NOT NULL,
    kind      TEXT NOT NULL,
    kind_by   TEXT NOT NULL,
    at        TEXT NOT NULL,
    PRIMARY KEY (record_id, version)
);

CREATE TABLE trades (
    id             TEXT PRIMARY KEY,
    file_hash      TEXT NOT NULL REFERENCES files(hash),
    row            INTEGER NOT NULL,
    date           TEXT NOT NULL,
    asset          TEXT NOT NULL,
    side           TEXT NOT NULL,
    qty            INTEGER NOT NULL,
    total_minor    INTEGER NOT NULL,
    total_currency TEXT NOT NULL,
    class          TEXT NOT NULL,
    isin           TEXT NOT NULL
);
CREATE INDEX trades_file ON trades(file_hash);

-- Pending edits: at most one per record, in first-queued order (seq).
CREATE TABLE queue (
    seq       INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id TEXT NOT NULL UNIQUE REFERENCES records(id),
    from_kind TEXT NOT NULL,
    to_kind   TEXT NOT NULL,
    at        TEXT NOT NULL
);

-- Applied edits, oldest first.
CREATE TABLE history (
    seq       INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id TEXT NOT NULL REFERENCES records(id),
    from_kind TEXT NOT NULL,
    to_kind   TEXT NOT NULL,
    at        TEXT NOT NULL
);

-- model.Settings, one JSON value per field.
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- data.json files already copied in, by SHA-256, so an interrupted
-- migration is finished rather than repeated.
CREATE TABLE legacy_json (
    sha256      TEXT PRIMARY KEY,
    imported_at TEXT NOT NULL
);
