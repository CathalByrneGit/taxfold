-- 0007_inputs: values the person typed in that no file holds (a coin's
-- price for valuing rewards, the market values in a merger or spin-off).
-- Removing one sets removed_at; the row stays as evidence.
CREATE TABLE inputs (
    id         TEXT PRIMARY KEY,
    kind       TEXT NOT NULL,
    body       TEXT NOT NULL,
    added_at   TEXT NOT NULL,
    removed_at TEXT NOT NULL DEFAULT ''
);
