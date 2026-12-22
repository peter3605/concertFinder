-- Drops what 0038 added. Safe at any time: the release before it neither reads
-- nor writes the column, and ignores the sales key in concerts.data. The next
-- listing fills the column again after a roll-forward.
BEGIN;
DROP INDEX IF EXISTS concerts_on_sale_at_idx;
ALTER TABLE concerts DROP COLUMN IF EXISTS on_sale_at;
COMMIT;
