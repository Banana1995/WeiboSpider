-- Frozen reference marks for reporting. These are never settlement instructions.
-- The raw account/stock records and their audited JSON are not migrated.
CREATE TABLE account_reporting_fx (
    account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    business_date TEXT NOT NULL,
    base TEXT NOT NULL CHECK(base IN ('CNY','HKD','USD')),
    quote TEXT NOT NULL CHECK(quote IN ('CNY','HKD','USD') AND quote<>base),
    payload TEXT NOT NULL CHECK(json_valid(payload)),
    PRIMARY KEY (account_id,business_date,base,quote)
) STRICT, WITHOUT ROWID;
CREATE TRIGGER account_reporting_fx_no_update BEFORE UPDATE ON account_reporting_fx
BEGIN SELECT RAISE(ABORT,'immutable reference mark'); END;
