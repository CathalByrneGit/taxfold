-- 0006_trade_from: for a "rename" trade (a ticker change or a token
-- migration such as MATIC to POL), the asset the holding moves from.
ALTER TABLE trades ADD COLUMN from_asset TEXT NOT NULL DEFAULT '';
