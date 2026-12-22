-- Find a show by its event key (CF-B45a; docs/specs/share-page.md).
--
-- The public share page is addressed by EventKey, which is a hash of the venue
-- day, venue and city: nothing a SQL query can recompute (Normalize is Go). The
-- upsert now writes it; rows from before are filled in by the server at start-up.
--
-- Nullable and not defaulted, so the release before this keeps writing rows
-- without it (CFI-10), and a row with NULL is simply not findable by key yet.
ALTER TABLE concerts ADD COLUMN IF NOT EXISTS event_key TEXT;
CREATE INDEX IF NOT EXISTS concerts_event_key_idx ON concerts (event_key) WHERE event_key IS NOT NULL;

-- The attraction names of the Ticketmaster listings merged into the row, in
-- Ticketmaster's order. The public page prints these and never the row's artist
-- name, which for a Spotify user's scan is the profile's spelling (CFI-1).
-- Nullable: rows from before, and a fallback-only answer, have none.
ALTER TABLE concerts ADD COLUMN IF NOT EXISTS tm_lineup TEXT[];
