-- Switching an account's base currency restates account-level amounts at each
-- record's own date. Identity, opening date and version steps stay immutable,
-- and the change must name the exact old and new currency in its audit row.
DROP TRIGGER accounts_no_update;
CREATE TRIGGER accounts_no_update BEFORE UPDATE ON accounts
WHEN NEW.id != OLD.id
  OR NEW.opening_date != OLD.opening_date
  OR NEW.version != OLD.version + 1
  OR NOT EXISTS (
      SELECT 1 FROM audit_log WHERE entity_type='account' AND entity_id=NEW.id
      AND account_id=NEW.id AND version=NEW.version AND action='replace'
  )
  OR (
      NEW.currency != OLD.currency AND NOT EXISTS (
          SELECT 1 FROM audit_log WHERE entity_type='account' AND entity_id=NEW.id
          AND account_id=NEW.id AND version=NEW.version AND action='replace'
          AND json_extract(metadata_json,'$.from_currency')=OLD.currency
          AND json_extract(metadata_json,'$.to_currency')=NEW.currency
      )
  )
  OR (NEW.opening_cash_minor != OLD.opening_cash_minor AND NEW.currency = OLD.currency)
BEGIN SELECT RAISE(ABORT, 'immutable account'); END;
