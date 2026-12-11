-- Support soft-archiving accounts without altering the immutable 001 accounts
-- table layout: archived accounts stay hidden from daily account views while
-- continuing to participate normally in portfolios and historical analytics.
CREATE TABLE account_archives (
    account_id TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    archived_at TEXT NOT NULL CHECK (length(trim(archived_at)) > 0)
) STRICT, WITHOUT ROWID;

CREATE TRIGGER account_archives_no_update BEFORE UPDATE ON account_archives
BEGIN SELECT RAISE(ABORT, 'immutable archive timestamp'); END;
