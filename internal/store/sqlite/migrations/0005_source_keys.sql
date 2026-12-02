-- 0005_source_keys: a key that identifies the same transaction across
-- overlapping exports (for example an exact timestamp), when the source gives
-- one. Importing a row whose key is already stored skips it, so exporting
-- "all time" again after a yearly export does not double-count anything.
ALTER TABLE records ADD COLUMN source_key TEXT NOT NULL DEFAULT '';
ALTER TABLE trades ADD COLUMN source_key TEXT NOT NULL DEFAULT '';
CREATE INDEX records_source_key ON records(source_key) WHERE source_key != '';
CREATE INDEX trades_source_key ON trades(source_key) WHERE source_key != '';
