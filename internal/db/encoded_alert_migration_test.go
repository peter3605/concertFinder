package db_test

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/peterho/concertfinder/internal/testdb"
)

// Migration 0037 (CF-B42d) on rows the site stored under "tm%3A".
func TestEncodedPickAlertMigrationRepairsRows(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	user, other := alertMigrationUser(t, pool), alertMigrationUser(t, pool)
	if _, err := pool.Exec(ctx, `
INSERT INTO user_subscribed_artists (user_id, spotify_artist_id, display_name, subscribed_at) VALUES
  ($1, 'tm%3AAlone', 'Alone',       '2026-01-01Z'),
  ($1, 'tm%3ATwin',  'Twin bad',    '2026-01-02Z'),
  ($1, 'tm:Twin',    'Twin good',   '2026-01-03Z'),
  ($1, 'tm%3aLower', 'Lower',       '2026-01-04Z'),
  ($1, 'spotifyID',  'Spotify one', '2026-01-05Z'),
  ($2, 'tm%3AAlone', 'Theirs',      '2026-01-06Z')`, user, other); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO user_alert_baselines (user_id, artist_id, location_key)
SELECT user_id, spotify_artist_id, 'here' FROM user_subscribed_artists`); err != nil {
		t.Fatal(err)
	}
	read := func(q string) []string {
		t.Helper()
		rows, err := pool.Query(ctx, q, user, other)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	wantSubs := []string{
		"mine|spotifyID|Spotify one|2026-01-05",
		"mine|tm:Alone|Alone|2026-01-01",
		"mine|tm:Lower|Lower|2026-01-04",
		"mine|tm:Twin|Twin good|2026-01-03",
		"theirs|tm:Alone|Theirs|2026-01-06",
	}
	// Only the baselines of rows that were never encoded survive.
	wantBaselines := []string{"mine|spotifyID|here", "mine|tm:Twin|here"}

	up, err := os.ReadFile("../../migrations/0037_repair_encoded_pick_alerts.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../migrations/0037_repair_encoded_pick_alerts.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range [][]byte{up, up, down, up} {
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatal(err)
		}
		subs := read(`
SELECT CASE user_id WHEN $1 THEN 'mine' WHEN $2 THEN 'theirs' END || '|' || spotify_artist_id || '|' ||
       display_name || '|' || to_char(subscribed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD')
FROM user_subscribed_artists ORDER BY 1`)
		slices.Sort(subs)
		if !slices.Equal(subs, wantSubs) {
			t.Fatalf("subscriptions = %q, want %q", subs, wantSubs)
		}
		baselines := read(`
SELECT CASE user_id WHEN $1 THEN 'mine' WHEN $2 THEN 'theirs' END || '|' || artist_id || '|' || location_key
FROM user_alert_baselines ORDER BY 1`)
		slices.Sort(baselines)
		if !slices.Equal(baselines, wantBaselines) {
			t.Fatalf("baselines = %q, want %q", baselines, wantBaselines)
		}
	}
}
