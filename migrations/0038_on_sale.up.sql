-- When tickets go on sale (CF-B44a; docs/specs/on-sale.md).
--
-- on_sale_at is the public on-sale time Ticketmaster gives, the same value as
-- data->'sales'->>'public_start', NULL when unknown. A column so the reminder's
-- query can find it by index. Nullable and additive: the release before this
-- one keeps writing concerts without it (CFI-10).
BEGIN;
ALTER TABLE concerts ADD COLUMN IF NOT EXISTS on_sale_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS concerts_on_sale_at_idx ON concerts (on_sale_at) WHERE on_sale_at IS NOT NULL;
COMMIT;
