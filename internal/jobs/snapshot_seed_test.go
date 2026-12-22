package jobs

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
)

// upsertSnapshot seeds a snapshot, passing the snapshot's own place as the
// server fallback so a person with no saved location may hold it (CF-B49). A
// skipped write is an error: a seed that wrote nothing would prove nothing.
func upsertSnapshot(ctx context.Context, pool *pgxpool.Pool, s db.ConcertSnapshot) error {
	key := func(c db.UserCity) string {
		return cityKey(c)
	}
	wrote, err := db.UpsertConcertSnapshot(ctx, pool, s, false, key, s.LocationKey)
	if err == nil && !wrote {
		err = errors.New("snapshot not written: not a current place of this user")
	}
	return err
}
