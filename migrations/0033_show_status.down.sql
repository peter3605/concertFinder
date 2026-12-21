-- Drops what 0033 added. Safe at any time: the release before it neither reads
-- nor writes any of this. What is lost is status history and the record of which
-- notices were sent, so a rollback followed by a roll-forward would send those
-- notices again for changes still inside their 48 hour window; saves that
-- already followed a moved show stay on the new date.
BEGIN;
DROP TABLE IF EXISTS user_show_notices;
ALTER TABLE user_saved_concerts DROP COLUMN IF EXISTS moved_from;
DROP INDEX IF EXISTS concerts_status_changed_idx;
DROP INDEX IF EXISTS concerts_tm_event_ids_idx;
ALTER TABLE concerts
  DROP COLUMN IF EXISTS superseded_by,
  DROP COLUMN IF EXISTS tm_event_ids,
  DROP COLUMN IF EXISTS as_of,
  DROP COLUMN IF EXISTS status_changed_at,
  DROP COLUMN IF EXISTS status;
COMMIT;
