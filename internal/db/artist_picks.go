package db

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxArtistPicks is how many artists one account may pick by hand
// (docs/public-path.md §2.2). Each pick costs about one Ticketmaster call per
// scan, so this is the line that keeps a manual user's nightly spend at the
// size the account-wide budget was planned around.
const MaxArtistPicks = 30

// ArtistPick is one artist a user chose from Ticketmaster's attraction search.
type ArtistPick struct {
	AttractionID string `json:"attraction_id"`
	Name         string `json:"name"`
	// Genre is Ticketmaster's, empty when the attraction has none.
	Genre string `json:"genre,omitempty"`
	// Alerts is whether the pick's bell is on: a subscription to its tm: ID
	// (CF-B42). Read-only; AddArtistPick ignores it.
	Alerts bool `json:"alerts"`
}

// AddArtistPick stores a pick. Idempotent: picking an artist already held
// refreshes its name and genre. Returns false when the user already holds
// MaxArtistPicks and this one is not among them.
//
// The cap check and the insert are one statement for the same reason as
// SubscribeArtist's, and the OR EXISTS keeps a full list able to refresh an
// entry it already holds.
func AddArtistPick(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, p ArtistPick) (bool, error) {
	const q = `
WITH written AS (
  INSERT INTO user_artist_picks (user_id, attraction_id, name, genre)
  SELECT $1::uuid, $2::text, $3::text, NULLIF($4::text, '')
  WHERE (SELECT count(*) FROM user_artist_picks WHERE user_id = $1) < $5::int
     OR EXISTS (
       SELECT 1 FROM user_artist_picks WHERE user_id = $1 AND attraction_id = $2
     )
  ON CONFLICT (user_id, attraction_id) DO UPDATE
    SET name = EXCLUDED.name, genre = EXCLUDED.genre
  RETURNING (xmax = 0) AS inserted
)
SELECT EXISTS (SELECT 1 FROM written), COALESCE((SELECT inserted FROM written), false)
`
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var ok, inserted bool
	if err := tx.QueryRow(ctx, q, userID, p.AttractionID, p.Name, p.Genre, MaxArtistPicks).Scan(&ok, &inserted); err != nil {
		return false, err
	}
	if inserted {
		// A new pick is about to be searched in full for the first time, so
		// whatever an earlier pick of the same artist baselined no longer
		// holds. Picking it again does not come through here (CF-B42).
		if _, err := tx.Exec(ctx, `DELETE FROM user_alert_baselines WHERE user_id = $1 AND artist_id = $2`, userID, "tm:"+p.AttractionID); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return ok, nil
}

// RemoveArtistPick deletes a pick. Removing one that is not held is not an
// error.
func RemoveArtistPick(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, attractionID string) error {
	_, err := pool.Exec(ctx, `DELETE FROM user_artist_picks WHERE user_id = $1 AND attraction_id = $2`, userID, attractionID)
	return err
}

// RemoveArtistPickAndAlert deletes a pick and its alert together, or neither.
func RemoveArtistPickAndAlert(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, attractionID string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM user_artist_picks WHERE user_id = $1 AND attraction_id = $2`, userID, attractionID); err != nil {
		return err
	}
	if err := unsubscribeTx(ctx, tx, userID, []string{"tm:" + attractionID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PickHasAlert reports whether the pick's bell is on.
func PickHasAlert(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, attractionID string) (bool, error) {
	var ok bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_subscribed_artists WHERE user_id = $1 AND spotify_artist_id = $2)`, userID, "tm:"+attractionID).Scan(&ok)
	return ok, err
}

// ListArtistPicks returns the user's picks in the order they were made, which
// is the order the scan searches them in.
func ListArtistPicks(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID) ([]ArtistPick, error) {
	const q = `
SELECT p.attraction_id, p.name, COALESCE(p.genre, ''),
       EXISTS (SELECT 1 FROM user_subscribed_artists s
                WHERE s.user_id = p.user_id AND s.spotify_artist_id = 'tm:' || p.attraction_id)
FROM user_artist_picks p
WHERE p.user_id = $1
ORDER BY p.created_at, p.attraction_id
`
	rows, err := pool.Query(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArtistPick{}
	for rows.Next() {
		var p ArtistPick
		if err := rows.Scan(&p.AttractionID, &p.Name, &p.Genre, &p.Alerts); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// HasArtistPicks reports whether the user holds at least one pick. It is the
// question the feed asks on every poll, so it is an EXISTS, not a count.
func HasArtistPicks(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID) (bool, error) {
	var ok bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_artist_picks WHERE user_id = $1)`, userID).Scan(&ok)
	return ok, err
}

// SetPickAlerts turns the bell on or off for every current pick at once and
// returns how many picks now have alerts. Turning on is all or nothing: past
// maxSubscribed it returns ok = false and changes nothing (CF-B42).
func SetPickAlerts(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, enabled bool, maxSubscribed int) (count int, ok bool, err error) {
	ps, err := ListArtistPicks(ctx, pool, userID)
	if err != nil {
		return 0, false, err
	}
	if enabled {
		artists := make([]AlertArtist, len(ps))
		for i, p := range ps {
			artists[i] = AlertArtist{ID: "tm:" + p.AttractionID, DisplayName: p.Name}
		}
		if len(artists) > 0 {
			if ok, err := SubscribeArtistsWithBaseline(ctx, pool, userID, artists, maxSubscribed); err != nil || !ok {
				return 0, false, err
			}
		}
	} else {
		ids := make([]string, len(ps))
		for i, p := range ps {
			ids[i] = "tm:" + p.AttractionID
		}
		if err := UnsubscribeArtists(ctx, pool, userID, ids); err != nil {
			return 0, false, err
		}
	}
	err = pool.QueryRow(ctx, `
SELECT count(*) FROM user_artist_picks p
WHERE p.user_id = $1 AND EXISTS (
  SELECT 1 FROM user_subscribed_artists s WHERE s.user_id = p.user_id AND s.spotify_artist_id = 'tm:' || p.attraction_id)`, userID).Scan(&count)
	return count, err == nil, err
}
