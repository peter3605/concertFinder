-- Extra cities (CF-B47a; docs/specs/cities.md, docs/decisions/0003).
--
-- An account without a Spotify identity may keep two places besides its home
-- (user_locations, unchanged). One row per place. The cap of two is enforced in
-- the insert (db.AddUserCity), under a per-user lock, not by this table.
--
-- Additive: the release before this neither reads nor writes it (CFI-10), and
-- cascading from users means deleting an account deletes its places.
CREATE TABLE IF NOT EXISTS user_cities (
  id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  latitude     DOUBLE PRECISION NOT NULL,
  longitude    DOUBLE PRECISION NOT NULL,
  radius_miles INT NOT NULL,
  label        TEXT NOT NULL,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS user_cities_user_idx ON user_cities (user_id);
