package db

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// What an artist alert already knows (CF-B42, docs/decisions/0001). A show is
// announced on a channel only if it appeared after that channel could have
// announced it. Two tables carry that: user_alert_known (shows a channel must
// not announce) and user_alert_baselines (this artist's existing shows at
// this place have been noted).

// PickScanGrace is how long before a snapshot's computed_at a pick must have
// been made for that scan to count as having covered it. It is
// jobs.ScanBudget: a pick made while the scan ran may have been missed by it.
// jobs has a test that the two stay equal.
const PickScanGrace = 5 * time.Minute

// AlertArtist names one artist to turn an alert on for.
type AlertArtist struct {
	ID          string
	DisplayName string
}

// SubscribeArtist adds one artist. See SubscribeArtistsWithBaseline.
func SubscribeArtist(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, spotifyArtistID, displayName string, maxSubscribed int) (bool, error) {
	return SubscribeArtistsWithBaseline(ctx, pool, userID, []AlertArtist{{ID: spotifyArtistID, DisplayName: displayName}}, maxSubscribed)
}

// SubscribeArtistsWithBaseline turns alerts on for a set of artists in one
// transaction: insert the subscriptions (a repeat call refreshes the name
// and changes nothing else), and for each *new* one write what the person
// already has as known and baselined, from every complete snapshot:
//
//   - the snapshot lists a show by this artist: those shows are noted as
//     known on both channels, whatever else holds;
//   - the place is baselined unless the snapshot's failed_artists hold the
//     artist, and either the artist is a current pick made more than
//     PickScanGrace before the snapshot was computed (that scan searched it
//     in full), or it is not a current pick and the snapshot lists it. An act
//     alone never covers a pick: genre listings stop at a horizon;
//   - else nothing; the next complete scan does it.
//
// Returns false, and changes nothing, when the new artists would take the
// user past maxSubscribed. The cap is checked under a lock on the user's row
// so two requests cannot both pass it; a rename of an artist already held is
// never refused.
func SubscribeArtistsWithBaseline(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, artists []AlertArtist, maxSubscribed int) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// NO KEY UPDATE conflicts with itself but not with the FK check's KEY
	// SHARE, so it serializes concurrent subscribers without blocking
	// anything else that touches the user.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID); err != nil {
		return false, err
	}
	ids := make([]string, len(artists))
	for i, a := range artists {
		ids[i] = a.ID
	}
	var held, fresh int
	const count = `
SELECT (SELECT count(*) FROM user_subscribed_artists WHERE user_id = $1),
       (SELECT count(DISTINCT x) FROM unnest($2::text[]) x
         WHERE NOT EXISTS (SELECT 1 FROM user_subscribed_artists WHERE user_id = $1 AND spotify_artist_id = x))`
	if err := tx.QueryRow(ctx, count, userID, ids).Scan(&held, &fresh); err != nil {
		return false, err
	}
	if held+fresh > maxSubscribed && fresh > 0 {
		return false, nil
	}
	const insert = `
INSERT INTO user_subscribed_artists (user_id, spotify_artist_id, display_name, subscribed_at)
VALUES ($1, $2, NULLIF($3::text, ''), now())
ON CONFLICT (user_id, spotify_artist_id) DO UPDATE
  SET display_name = COALESCE(EXCLUDED.display_name, user_subscribed_artists.display_name)
RETURNING (xmax = 0)`
	for _, a := range artists {
		var inserted bool
		if err := tx.QueryRow(ctx, insert, userID, a.ID, a.DisplayName).Scan(&inserted); err != nil {
			return false, err
		}
		if inserted {
			if err := baselineFromSnapshots(ctx, tx, userID, a.ID); err != nil {
				return false, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func baselineFromSnapshots(ctx context.Context, tx pgx.Tx, userID uuid.UUID, artistID string) error {
	const known = `
INSERT INTO user_alert_known (user_id, dedup_key, channel)
SELECT $1, r.key, ch
FROM user_concert_snapshots s,
     jsonb_each(s.artist_refs) AS r(key, value),
     unnest(ARRAY['email', 'push']) AS ch
WHERE s.user_id = $1 AND s.complete AND r.value ->> 'id' = $2
ON CONFLICT DO NOTHING`
	if _, err := tx.Exec(ctx, known, userID, artistID); err != nil {
		return err
	}
	const baseline = `
INSERT INTO user_alert_baselines (user_id, artist_id, location_key)
SELECT $1, $2, s.location_key
FROM user_concert_snapshots s
WHERE s.user_id = $1 AND s.complete
  AND NOT ($2 = ANY(s.failed_artists))
  AND (
    (NOT EXISTS (SELECT 1 FROM user_artist_picks p WHERE p.user_id = $1 AND 'tm:' || p.attraction_id = $2)
      AND EXISTS (SELECT 1 FROM jsonb_each(s.artist_refs) r WHERE r.value ->> 'id' = $2))
    OR EXISTS (
      SELECT 1 FROM user_artist_picks p
       WHERE p.user_id = $1 AND 'tm:' || p.attraction_id = $2
         AND p.created_at < s.computed_at - make_interval(secs => $3::float8)
    )
  )
ON CONFLICT DO NOTHING`
	_, err := tx.Exec(ctx, baseline, userID, artistID, PickScanGrace.Seconds())
	return err
}

// UnsubscribeArtist removes an artist. Idempotent — missing rows are fine.
func UnsubscribeArtist(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, spotifyArtistID string) error {
	return UnsubscribeArtists(ctx, pool, userID, []string{spotifyArtistID})
}

// UnsubscribeArtists removes several artists in one transaction, along with
// their baselines (by cascade) and the known rows for shows the person's
// snapshots list under them.
func UnsubscribeArtists(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, ids []string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := unsubscribeTx(ctx, tx, userID, ids); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func unsubscribeTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID, ids []string) error {
	const known = `
DELETE FROM user_alert_known k
USING (
  SELECT DISTINCT r.key
  FROM user_concert_snapshots s, jsonb_each(s.artist_refs) AS r(key, value)
  WHERE s.user_id = $1 AND r.value ->> 'id' = ANY($2)
) gone
WHERE k.user_id = $1 AND k.dedup_key = gone.key`
	if _, err := tx.Exec(ctx, known, userID, ids); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM user_subscribed_artists WHERE user_id = $1 AND spotify_artist_id = ANY($2)`, userID, ids)
	return err
}

// AlertBaselinedArtists returns the artists whose existing shows at this
// place have been noted.
func AlertBaselinedArtists(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, locationKey string) (map[string]struct{}, error) {
	rows, err := pool.Query(ctx, `SELECT artist_id FROM user_alert_baselines WHERE user_id = $1 AND location_key = $2`, userID, locationKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]struct{}{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}

// WriteAlertBaselines baselines artists at a place. targets are artists the
// scan searched in full; seen are artists only found in what it returned (a
// genre listing), which are baselined unless they are current picks, because a
// pick's own scan has not run yet. Only artists the user is subscribed to are
// written (the foreign key would refuse the rest, and a subscription removed
// mid-scan must not fail the call). The pick check is in the same statement.
func WriteAlertBaselines(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, locationKey string, targets, seen []string) error {
	if len(targets) == 0 && len(seen) == 0 {
		return nil
	}
	const q = `
INSERT INTO user_alert_baselines (user_id, artist_id, location_key)
SELECT $1, a.spotify_artist_id, $2
FROM user_subscribed_artists a
WHERE a.user_id = $1
  AND (a.spotify_artist_id = ANY($3)
       OR (a.spotify_artist_id = ANY($4)
           AND NOT EXISTS (SELECT 1 FROM user_artist_picks p
                            WHERE p.user_id = $1 AND 'tm:' || p.attraction_id = a.spotify_artist_id)))
ON CONFLICT DO NOTHING`
	_, err := pool.Exec(ctx, q, userID, locationKey, targets, seen)
	return err
}

// NoteAlertKnown records shows a channel's alert must not announce.
func NoteAlertKnown(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, ch Channel, dedupKeys []string) error {
	if len(dedupKeys) == 0 {
		return nil
	}
	const q = `
INSERT INTO user_alert_known (user_id, dedup_key, channel)
SELECT $1, k, $2 FROM unnest($3::text[]) AS k
ON CONFLICT DO NOTHING`
	_, err := pool.Exec(ctx, q, userID, string(ch), dedupKeys)
	return err
}

// FilterUnknownDedupKeys returns the candidates not noted as known on this
// channel, in the order given.
func FilterUnknownDedupKeys(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, ch Channel, candidates []string) ([]string, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	rows, err := pool.Query(ctx, `SELECT dedup_key FROM user_alert_known WHERE user_id = $1 AND channel = $2 AND dedup_key = ANY($3)`, userID, string(ch), candidates)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	known := map[string]struct{}{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		known[k] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(candidates))
	for _, k := range candidates {
		if _, ok := known[k]; !ok {
			out = append(out, k)
		}
	}
	return out, nil
}

// PruneAlertKnown drops known rows for shows no longer in concerts, which the
// janitor prunes a week after the show.
func PruneAlertKnown(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	const q = `DELETE FROM user_alert_known k WHERE NOT EXISTS (SELECT 1 FROM concerts c WHERE c.dedup_key = k.dedup_key)`
	tag, err := pool.Exec(ctx, q)
	return tag.RowsAffected(), err
}
