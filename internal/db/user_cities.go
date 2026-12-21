package db

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxExtraCities is how many places besides home an account may keep
// (docs/specs/cities.md). Each costs a scan at its own location every night.
const MaxExtraCities = 2

// UserCity is one extra place.
type UserCity struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	Latitude    float64
	Longitude   float64
	RadiusMiles int
	Label       string
	CreatedAt   time.Time
}

// ErrTooManyCities is returned by AddUserCity when the account already holds
// MaxExtraCities.
var ErrTooManyCities = errors.New("db: too many extra cities")

// ErrLocationCap is returned by AddUserCity when the account has used its
// daily location slots and this place is not one of them.
var ErrLocationCap = errors.New("db: daily location cap reached")

// AddUserCity stores a city, or returns ErrTooManyCities at the cap. The count
// and the insert run in one transaction under a per-user advisory lock, so two
// adds racing for the last place cannot both count one.
func AddUserCity(ctx context.Context, pool *pgxpool.Pool, c UserCity, locationKey string, dailyLocationCap int) (UserCity, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return UserCity{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('user_cities:' || $1::text, 0))`, c.UserID); err != nil {
		return UserCity{}, err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM user_cities WHERE user_id = $1`, c.UserID).Scan(&n); err != nil {
		return UserCity{}, err
	}
	if n >= MaxExtraCities {
		return UserCity{}, ErrTooManyCities
	}
	// The visit is claimed here, after the count and before the insert, in the
	// same transaction: an add refused for either reason spends no slot.
	allowed, err := recordLocationVisit(ctx, tx, c.UserID, locationKey, dailyLocationCap)
	if err != nil {
		return UserCity{}, err
	}
	if !allowed {
		return UserCity{}, ErrLocationCap
	}
	out := c
	if err := tx.QueryRow(ctx, `
INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, created_at`, c.UserID, c.Latitude, c.Longitude, c.RadiusMiles, c.Label).Scan(&out.ID, &out.CreatedAt); err != nil {
		return UserCity{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return UserCity{}, err
	}
	return out, nil
}

// ListUserCities returns the user's extra cities, oldest first.
func ListUserCities(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID) ([]UserCity, error) {
	rows, err := pool.Query(ctx, `
SELECT id, user_id, latitude, longitude, radius_miles, label, created_at
FROM user_cities WHERE user_id = $1 ORDER BY created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UserCity{}
	for rows.Next() {
		var c UserCity
		if err := rows.Scan(&c.ID, &c.UserID, &c.Latitude, &c.Longitude, &c.RadiusMiles, &c.Label, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetUserCity returns the user's own city, and false when there is none with
// that id or it is another user's: the one lookup behind city=<id>, so a
// guessed id reads as absent.
func GetUserCity(ctx context.Context, pool *pgxpool.Pool, userID, id uuid.UUID) (UserCity, bool, error) {
	var c UserCity
	err := pool.QueryRow(ctx, `
SELECT id, user_id, latitude, longitude, radius_miles, label, created_at
FROM user_cities WHERE id = $1 AND user_id = $2`, id, userID).
		Scan(&c.ID, &c.UserID, &c.Latitude, &c.Longitude, &c.RadiusMiles, &c.Label, &c.CreatedAt)
	if err != nil {
		if errors.Is(err, ErrNoRows) {
			return UserCity{}, false, nil
		}
		return UserCity{}, false, err
	}
	return c, true, nil
}

// ListAllUserCities returns every extra city of every user, for the nightly
// fanout and the janitor, which filter by who may use them.
func ListAllUserCities(ctx context.Context, pool *pgxpool.Pool) ([]UserCity, error) {
	rows, err := pool.Query(ctx, `
SELECT c.id, c.user_id, c.latitude, c.longitude, c.radius_miles, c.label, c.created_at
FROM user_cities c ORDER BY c.user_id, c.created_at, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserCity
	for rows.Next() {
		var c UserCity
		if err := rows.Scan(&c.ID, &c.UserID, &c.Latitude, &c.Longitude, &c.RadiusMiles, &c.Label, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteUserCity deletes the user's city and, in the same transaction, the
// snapshot filed under its location key (computed by the caller with
// jobs.LocationKey: one formatter). Reports false when the city is not this
// user's.
func DeleteUserCity(ctx context.Context, pool *pgxpool.Pool, userID, id uuid.UUID, locationKey func(UserCity) string) (bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	var c UserCity
	err = tx.QueryRow(ctx, `
DELETE FROM user_cities WHERE id = $1 AND user_id = $2
RETURNING id, user_id, latitude, longitude, radius_miles, label, created_at`, id, userID).
		Scan(&c.ID, &c.UserID, &c.Latitude, &c.Longitude, &c.RadiusMiles, &c.Label, &c.CreatedAt)
	if err != nil {
		if errors.Is(err, ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	// Another city, or home, at the same place keeps the snapshot: the key is
	// the place, not the row.
	key := locationKey(c)
	shared := false
	others, err := tx.Query(ctx, `
SELECT latitude, longitude, radius_miles FROM user_cities WHERE user_id = $1
UNION ALL
SELECT latitude, longitude, radius_miles FROM user_locations WHERE user_id = $1`, userID)
	if err != nil {
		return false, err
	}
	for others.Next() {
		o := UserCity{UserID: userID}
		if err := others.Scan(&o.Latitude, &o.Longitude, &o.RadiusMiles); err != nil {
			others.Close()
			return false, err
		}
		if locationKey(o) == key {
			shared = true
		}
	}
	others.Close()
	if err := others.Err(); err != nil {
		return false, err
	}
	if !shared {
		if _, err := tx.Exec(ctx, `DELETE FROM user_concert_snapshots WHERE user_id = $1 AND location_key = $2`, userID, key); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// ListUsableUserCities is ListAllUserCities for accounts that may use them
// (no Spotify identity): what the janitor keeps snapshots for.
func ListUsableUserCities(ctx context.Context, pool *pgxpool.Pool) ([]UserCity, error) {
	rows, err := pool.Query(ctx, `
SELECT c.id, c.user_id, c.latitude, c.longitude, c.radius_miles, c.label, c.created_at
FROM user_cities c JOIN users u ON u.id = c.user_id
WHERE COALESCE(u.spotify_user_id, '') = ''
ORDER BY c.user_id, c.created_at, c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserCity
	for rows.Next() {
		var c UserCity
		if err := rows.Scan(&c.ID, &c.UserID, &c.Latitude, &c.Longitude, &c.RadiusMiles, &c.Label, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
