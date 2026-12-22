-- Both tables are derived bookkeeping. Dropping them loses only the record of
-- which shows were already noted; the release before 0036 never reads them.
DROP TABLE IF EXISTS user_alert_baselines;
DROP TABLE IF EXISTS user_alert_known;
ALTER TABLE user_concert_snapshots DROP COLUMN IF EXISTS failed_artists;
