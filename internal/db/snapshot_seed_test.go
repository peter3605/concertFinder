package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// upsertSnapshot seeds a snapshot, passing the snapshot's own place as the
// server fallback so a person with no saved location may hold it (CF-B49). A
// skipped write is an error: a seed that wrote nothing would prove nothing.
func upsertSnapshot(ctx context.Context, pool *pgxpool.Pool, s ConcertSnapshot) error {
	key := func(c UserCity) string {
		return fmt.Sprintf("%.4f,%.4f,%d", c.Latitude, c.Longitude, c.RadiusMiles)
	}
	wrote, err := UpsertConcertSnapshot(ctx, pool, s, false, key, s.LocationKey)
	if err == nil && !wrote {
		err = errors.New("snapshot not written: not a current place of this user")
	}
	return err
}
