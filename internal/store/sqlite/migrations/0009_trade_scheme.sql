-- 0009_trade_scheme: shares acquired through an employer scheme (RSU,
-- ESPP). total_minor is then the market value on the day (the CGT cost)
-- and paid_minor what the person paid, in the same currency.
ALTER TABLE trades ADD COLUMN scheme TEXT NOT NULL DEFAULT '';
ALTER TABLE trades ADD COLUMN paid_minor INTEGER NOT NULL DEFAULT 0;
