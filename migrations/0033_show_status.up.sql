-- Canceled, postponed and rescheduled shows (CF-B43a; docs/specs/show-status.md,
-- docs/decisions/0002-notices-about-a-saved-show.md).
--
-- Every column is nullable or defaulted, and every statement is additive: the
-- release before this one keeps writing concerts and saves without any of
-- them (CFI-10).

-- What Ticketmaster last said about the show, and when it was asked.
--   status             'canceled' | 'postponed' | 'rescheduled', NULL when normal
--   status_changed_at  when the stored status last changed to a non-NULL value
--   as_of              when Ticketmaster answered (an older answer never
--                      overwrites a newer row); NULL is oldest
--   tm_event_ids       the Ticketmaster event IDs merged into this row, for
--                      recognising the same event on another day
--   superseded_by      the dedup_key of the row a moved show became
ALTER TABLE concerts
  ADD COLUMN IF NOT EXISTS status            TEXT,
  ADD COLUMN IF NOT EXISTS status_changed_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS as_of             TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS tm_event_ids      TEXT[] NOT NULL DEFAULT '{}',
  ADD COLUMN IF NOT EXISTS superseded_by     TEXT;
CREATE INDEX IF NOT EXISTS concerts_tm_event_ids_idx ON concerts USING GIN (tm_event_ids);
-- The hourly notice sweep reads only the rows that have something to say.
CREATE INDEX IF NOT EXISTS concerts_status_changed_idx
  ON concerts (status_changed_at) WHERE status IN ('canceled', 'postponed');

-- The venue day a person first saved, "2006-01-02", when their save followed a
-- moved show to its new date. NULL for every save that never moved.
ALTER TABLE user_saved_concerts
  ADD COLUMN IF NOT EXISTS moved_from TEXT;

-- One row per person, show, kind of notice and channel, written after the send.
-- A separate ledger from user_digest_sent on purpose: that one says "announced
-- as new", and a notice is about a show the person was already told about.
CREATE TABLE IF NOT EXISTS user_show_notices (
  user_id   UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  dedup_key TEXT        NOT NULL,
  kind      TEXT        NOT NULL,
  channel   TEXT        NOT NULL CHECK (channel IN ('email', 'push')),
  sent_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, dedup_key, kind, channel)
);
