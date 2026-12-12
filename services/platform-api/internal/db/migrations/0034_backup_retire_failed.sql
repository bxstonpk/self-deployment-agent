-- A failed differential has no base (it failed before one was recorded),
-- which 0020's check allowed only while its status stays 'failed'. Retiring
-- it after the next full (DEC-025) sets status 'deleted', so the UPDATE
-- broke the check (23514) and the row stayed for good, logged again every
-- week. Seen on the LAN host: two failed differentials from 2026-10-28 and
-- 2026-11-16, never retired.
--
-- The base only matters for a backup that can be restored: one that
-- succeeded. Failed and deleted rows are records only.
ALTER TABLE database_backups DROP CONSTRAINT database_backups_check;
ALTER TABLE database_backups ADD CONSTRAINT database_backups_base_check
    CHECK ((kind = 'differential') = (base_backup_id IS NOT NULL) OR status <> 'succeeded');
