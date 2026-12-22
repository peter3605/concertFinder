package db

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SaveAffinityProfile upserts the JSONB blob for a user. Callers marshal their
// own artist-list type; the db layer stays decoupled from spotify types.
//
// It writes nothing, and reports false, when the account is not connected to
// Spotify, read under the same lock DisconnectSpotify takes (CF-B50): a
// refresh under way would otherwise put the deleted profile back for a TTL.
func SaveAffinityProfile(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, artistsJSON []byte) (bool, error) {
	const q = `
INSERT INTO affinity_profiles (user_id, artists, computed_at)
VALUES ($1, $2, now())
ON CONFLICT (user_id) DO UPDATE SET
  artists     = EXCLUDED.artists,
  computed_at = EXCLUDED.computed_at
`
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	_, connected, err := lockUserPlaces(ctx, tx, userID)
	if err != nil || !connected {
		return false, err
	}
	if _, err := tx.Exec(ctx, q, userID, artistsJSON); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// LoadFreshAffinityProfile returns the blob only if it was computed within ttl.
// On stale/missing, returns (nil, zero, false, nil).
func LoadFreshAffinityProfile(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, ttl time.Duration) ([]byte, time.Time, bool, error) {
	const q = `SELECT artists, computed_at FROM affinity_profiles WHERE user_id = $1 AND computed_at > $2`
	cutoff := time.Now().Add(-ttl)
	var blob []byte
	var computedAt time.Time
	err := pool.QueryRow(ctx, q, userID, cutoff).Scan(&blob, &computedAt)
	if err != nil {
		if err == ErrNoRows {
			return nil, time.Time{}, false, nil
		}
		return nil, time.Time{}, false, err
	}
	return blob, computedAt, true, nil
}
