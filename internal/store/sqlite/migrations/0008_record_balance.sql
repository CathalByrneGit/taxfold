-- 0008_record_balance: the account balance a statement prints after a
-- transaction, when it gives one. NULL when the export has none. Used for
-- running-balance checks and effective interest rates.
ALTER TABLE records ADD COLUMN balance_minor INTEGER;
ALTER TABLE records ADD COLUMN balance_currency TEXT NOT NULL DEFAULT '';
