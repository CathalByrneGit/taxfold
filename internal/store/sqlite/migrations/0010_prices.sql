-- 0010_prices: online prices (crypto from Kraken, shares from Yahoo), kept
-- apart from the prices the person types in (inputs), which can feed tax
-- figures. These are for display only (AGENTS.md #8): no figure may read them.
-- One row in price_fetches per refresh; the latest per source is the current
-- price and older ones stay as history, trimmed by the store.
CREATE TABLE price_fetches (
    id         INTEGER PRIMARY KEY,
    source     TEXT NOT NULL,
    fetched_at TEXT NOT NULL,
    missed     TEXT NOT NULL DEFAULT '[]'
);
CREATE TABLE prices (
    fetch_id INTEGER NOT NULL REFERENCES price_fetches(id) ON DELETE CASCADE,
    asset    TEXT NOT NULL,
    eur      TEXT NOT NULL,
    symbol   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (fetch_id, asset)
);
