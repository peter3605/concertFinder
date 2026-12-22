package db_test

import (
	"context"
	"os"
	"testing"

	"github.com/peterho/concertfinder/internal/testdb"
)

// CF-B42d: one artist stored under both hex cases, with no "tm:" twin, must
// fold into one alert rather than fail the migration on its own key.
func TestEncodedPickAlertMigrationFoldsBothHexCases(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	user := alertMigrationUser(t, pool)
	if _, err := pool.Exec(ctx, `
INSERT INTO user_subscribed_artists (user_id, spotify_artist_id, display_name, subscribed_at) VALUES
  ($1, 'tm%3aBoth', 'Later',   '2026-01-02Z'),
  ($1, 'tm%3ABoth', 'Earlier', '2026-01-01Z')`, user); err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile("../../migrations/0037_repair_encoded_pick_alerts.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(up)); err != nil {
		t.Fatal(err)
	}
	var n int
	var id, name string
	if err := pool.QueryRow(ctx, `
SELECT count(*), min(spotify_artist_id), min(display_name)
FROM user_subscribed_artists WHERE user_id = $1`, user).Scan(&n, &id, &name); err != nil {
		t.Fatal(err)
	}
	if n != 1 || id != "tm:Both" || name != "Earlier" {
		t.Errorf("got %d rows, id %q, name %q; want one tm:Both named Earlier", n, id, name)
	}
}
