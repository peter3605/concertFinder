-- What an artist alert already knows (CF-B42, docs/decisions/0001).
--
-- user_alert_known: shows a channel's alert must not announce, because the
-- person could already see them. Kept apart from user_digest_sent, which the
-- weekly digest shares on the email channel: marking a show there would drop
-- it from the digest.
--
-- user_alert_baselines: this artist's existing shows at this place have been
-- noted. Until the row exists a scan notes what it finds and announces
-- nothing for that artist. The FK removes it with the subscription.
--
-- The release before this one ignores both tables (CFI-10): a subscription it
-- adds has no baseline and gets one at the next complete scan.
CREATE TABLE IF NOT EXISTS user_alert_known (
  user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  dedup_key  TEXT NOT NULL,
  channel    TEXT NOT NULL CHECK (channel IN ('email', 'push')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, dedup_key, channel)
);

CREATE TABLE IF NOT EXISTS user_alert_baselines (
  user_id     UUID NOT NULL,
  artist_id   TEXT NOT NULL,
  location_key TEXT NOT NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, artist_id, location_key),
  FOREIGN KEY (user_id, artist_id)
    REFERENCES user_subscribed_artists (user_id, spotify_artist_id) ON DELETE CASCADE
);

-- Target IDs whose Ticketmaster lookup failed or came back partial in the scan
-- that wrote the snapshot. The scan is still complete, but those artists were
-- not searched in full, so a baseline must not be written from it.
ALTER TABLE user_concert_snapshots ADD COLUMN IF NOT EXISTS failed_artists TEXT[] NOT NULL DEFAULT '{}';

-- People who already use the bell miss nothing at the deploy: every existing
-- subscription gets a baseline at every place its owner has a snapshot for.
INSERT INTO user_alert_baselines (user_id, artist_id, location_key)
SELECT a.user_id, a.spotify_artist_id, s.location_key
FROM user_subscribed_artists a
JOIN user_concert_snapshots s ON s.user_id = a.user_id
ON CONFLICT DO NOTHING;
