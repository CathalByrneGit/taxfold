-- 0003_model_calls: evidence of every model call (AGENTS.md #8): when, what
-- for, where it went, which model, a SHA-256 of exactly what was sent and of
-- the reply, how many rows of which file, and how it ended. The prompt itself
-- is not kept; its hash proves what a preview showed was what was sent.
CREATE TABLE model_calls (
    seq           INTEGER PRIMARY KEY AUTOINCREMENT,
    at            TEXT NOT NULL,
    purpose       TEXT NOT NULL,
    provider      TEXT NOT NULL,
    endpoint      TEXT NOT NULL,
    model         TEXT NOT NULL,
    prompt_sha256 TEXT NOT NULL,
    reply_sha256  TEXT NOT NULL,
    file_sha256   TEXT NOT NULL,
    rows_sent     INTEGER NOT NULL,
    outcome       TEXT NOT NULL
);
