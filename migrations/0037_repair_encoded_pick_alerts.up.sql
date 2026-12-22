-- Repair artist alerts stored under an encoded ID (CF-B42d).
--
-- The site sent "tm:<id>" as "tm%3A<id>" in the path and the server stored it
-- as it came, so the alert matched no act. Each such row is copied to its
-- "tm:" ID, keeping the name and time (a "tm:" row already there wins), and
-- then removed. Not an UPDATE of the key: user_alert_baselines references it,
-- and the old rows' baselines go with them by cascade.
--
-- No baseline is written for a repaired row, so the next scan that covers the
-- artist notes what is listed and announces nothing. Spotify IDs are letters
-- and digits and cannot match. Running this again finds nothing to do.
INSERT INTO user_subscribed_artists (user_id, spotify_artist_id, subscribed_at, display_name)
SELECT user_id, 'tm:' || substr(spotify_artist_id, 6), subscribed_at, display_name
FROM user_subscribed_artists
WHERE lower(left(spotify_artist_id, 5)) = 'tm%3a'
ORDER BY subscribed_at
ON CONFLICT DO NOTHING;

DELETE FROM user_subscribed_artists
WHERE lower(left(spotify_artist_id, 5)) = 'tm%3a';
