-- Maintenance only. A mistaken append has no duplicate to pair with. Require
-- its original batch and a prior, audited void of the unedited imported row.
CREATE TRIGGER validate_misimport_removal BEFORE INSERT ON audit_log
WHEN NEW.entity_type='account_record' AND NEW.action='remove_misimport'
BEGIN
    SELECT CASE WHEN NEW.source!='human' OR trim(NEW.correlation_id)='' OR NEW.after_json!='null'
        OR coalesce(length(trim(json_extract(NEW.metadata_json,'$.reason'))),0)=0 OR NOT EXISTS (
        SELECT 1 FROM account_records r
        JOIN audit_log v ON v.account_id=r.account_id AND v.entity_type='account_record' AND v.entity_id=r.id
            AND v.action='void' AND v.version=r.version AND v.after_json=r.payload
        JOIN audit_log i ON i.account_id=r.account_id AND i.entity_type='import_row' AND i.action='import'
            AND i.entity_id=CAST(r.sequence AS TEXT) AND i.recorded_at=r.created_at
            AND json_extract(i.metadata_json,'$.account_record_id')=r.id
            AND json_extract(i.metadata_json,'$.batch_id')=json_extract(NEW.metadata_json,'$.batch_id')
        JOIN audit_log b ON b.account_id=r.account_id AND b.entity_type='import' AND b.action='append'
            AND b.entity_id=CAST(json_extract(i.metadata_json,'$.batch_id') AS TEXT)
            AND b.correlation_id=i.correlation_id AND b.recorded_at=i.recorded_at
        WHERE r.account_id=NEW.account_id AND r.id=NEW.entity_id AND r.id='import-'||r.sequence
            AND r.origin='import' AND r.voided=1 AND r.version=2 AND NEW.version=r.version+1
            AND r.payload=NEW.before_json AND r.business_date=json_extract(NEW.metadata_json,'$.from_date')
    ) THEN RAISE(ABORT,'invalid misimport removal') END;
END;

DROP INDEX audit_duplicate_removed;
CREATE UNIQUE INDEX audit_import_removed ON audit_log(account_id,entity_id)
    WHERE entity_type='account_record' AND action IN ('remove_duplicate','remove_misimport');

DROP TRIGGER account_records_no_delete;
CREATE TRIGGER account_records_no_delete BEFORE DELETE ON account_records
WHEN NOT EXISTS(SELECT 1 FROM audit_log WHERE entity_type='account_delete' AND account_id=OLD.account_id)
 AND NOT EXISTS(SELECT 1 FROM audit_log WHERE entity_type='account_record' AND action IN ('remove_duplicate','remove_misimport')
    AND account_id=OLD.account_id AND entity_id=OLD.id AND version=OLD.version+1 AND before_json=OLD.payload)
BEGIN SELECT RAISE(ABORT,'retain account record'); END;

DROP TRIGGER apply_duplicate_removal;
CREATE TRIGGER apply_import_removal AFTER INSERT ON audit_log
WHEN NEW.entity_type='account_record' AND NEW.action IN ('remove_duplicate','remove_misimport')
BEGIN DELETE FROM account_records WHERE account_id=NEW.account_id AND id=NEW.entity_id; END;

DROP TRIGGER account_records_no_retired_id;
CREATE TRIGGER account_records_no_retired_id BEFORE INSERT ON account_records
WHEN EXISTS(SELECT 1 FROM audit_log WHERE entity_type='account_record' AND action IN ('remove_duplicate','remove_misimport')
    AND account_id=NEW.account_id AND entity_id=NEW.id)
BEGIN SELECT RAISE(ABORT,'account record id retired'); END;
