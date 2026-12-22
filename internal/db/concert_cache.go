package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// GetCachedConcerts returns the cached blob if fetched_at is within ttl.
// (nil, false, nil) on miss or stale.
func GetCachedConcerts(ctx context.Context, pool *pgxpool.Pool, key string, ttl time.Duration) ([]byte, bool, error) {
	blob, _, ok, err := GetCachedConcertsAt(ctx, pool, key, ttl)
	return blob, ok, err
}

// GetCachedConcertsAt is GetCachedConcerts that also says when the row was
// fetched, which is the moment Ticketmaster answered (CF-B43: a listing served
// from the cache is exactly that old, and an older answer must never overwrite
// a newer stored show).
func GetCachedConcertsAt(ctx context.Context, pool *pgxpool.Pool, key string, ttl time.Duration) (blob []byte, fetchedAt time.Time, ok bool, err error) {
	const q = `SELECT results, fetched_at FROM concert_cache WHERE cache_key = $1 AND fetched_at > $2`
	cutoff := time.Now().Add(-ttl)
	err = pool.QueryRow(ctx, q, key, cutoff).Scan(&blob, &fetchedAt)
	if err != nil {
		if errors.Is(err, ErrNoRows) {
			return nil, time.Time{}, false, nil
		}
		return nil, time.Time{}, false, err
	}
	return blob, fetchedAt, true, nil
}

func SaveCachedConcerts(ctx context.Context, pool *pgxpool.Pool, key string, blob []byte) error {
	const q = `
INSERT INTO concert_cache (cache_key, results, fetched_at)
VALUES ($1, $2, now())
ON CONFLICT (cache_key) DO UPDATE SET results = EXCLUDED.results, fetched_at = EXCLUDED.fetched_at, horizon = NULL
`
	_, err := pool.Exec(ctx, q, key, blob)
	return err
}

// GetCachedListing is GetCachedConcerts for a genre listing, which also
// carries its horizon (migration 0027): the venue-local day of the first date
// the listing does not fully cover, "" when it is complete.
func GetCachedListing(ctx context.Context, pool *pgxpool.Pool, key string, ttl time.Duration) (blob []byte, horizon string, ok bool, err error) {
	blob, horizon, _, ok, err = GetCachedListingAt(ctx, pool, key, ttl)
	return blob, horizon, ok, err
}

// GetCachedListingAt is GetCachedListing that also returns fetched_at; see
// GetCachedConcertsAt.
func GetCachedListingAt(ctx context.Context, pool *pgxpool.Pool, key string, ttl time.Duration) (blob []byte, horizon string, fetchedAt time.Time, ok bool, err error) {
	const q = `SELECT results, COALESCE(horizon, ''), fetched_at FROM concert_cache WHERE cache_key = $1 AND fetched_at > $2`
	err = pool.QueryRow(ctx, q, key, time.Now().Add(-ttl)).Scan(&blob, &horizon, &fetchedAt)
	if err != nil {
		if errors.Is(err, ErrNoRows) {
			return nil, "", time.Time{}, false, nil
		}
		return nil, "", time.Time{}, false, err
	}
	return blob, horizon, fetchedAt, true, nil
}

// SaveCachedListing stores a genre listing with its horizon. The payload is
// the same []ticketmaster.Event shape every other tm: row holds, so the
// signed-out discover view reads these rows like any other.
func SaveCachedListing(ctx context.Context, pool *pgxpool.Pool, key string, blob []byte, horizon string) error {
	const q = `
INSERT INTO concert_cache (cache_key, results, fetched_at, horizon)
VALUES ($1, $2, now(), NULLIF($3::text, ''))
ON CONFLICT (cache_key) DO UPDATE SET results = EXCLUDED.results, fetched_at = EXCLUDED.fetched_at, horizon = EXCLUDED.horizon
`
	_, err := pool.Exec(ctx, q, key, blob, horizon)
	return err
}

// ScanCachedConcerts returns raw cached payloads whose cache_key starts with
// prefix and which were fetched within maxAge, newest first and capped at
// limit rows.
//
// GetCachedConcerts answers "what did we last get for this exact artist in
// this exact place"; this answers "what have we got for anywhere lately",
// which is what the signed-out discover view is built from. It is a read of
// data already paid for: nothing about this path can reach an upstream API
// or the rate ledger.
func ScanCachedConcerts(ctx context.Context, pool *pgxpool.Pool, prefix string, maxAge time.Duration, limit int) ([][]byte, error) {
	const q = `
SELECT results FROM concert_cache
WHERE starts_with(cache_key, $1) AND fetched_at > $2
ORDER BY fetched_at DESC
LIMIT $3
`
	rows, err := pool.Query(ctx, q, prefix, time.Now().Add(-maxAge), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var blob []byte
		if err := rows.Scan(&blob); err != nil {
			return nil, err
		}
		out = append(out, blob)
	}
	return out, rows.Err()
}
