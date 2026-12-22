package db_test

import (
	"context"
	"os"
	"testing"
	"time"

	. "github.com/peterho/concertfinder/internal/db"
)

// The release before 0033 on the 0033 schema, over rows the new release has
// filled in (CFI-10): the statements are that release's own, verbatim.
func TestPreviousReleaseWorksOverRowsWithStatus(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertUser(t, pool, "rollout@example.com")
	asOf := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	day := time.Now().Add(240 * time.Hour)
	if err := UpsertConcerts(ctx, pool, []ConcertRow{{DedupKey: "ro", Data: []byte(`{"status":"canceled"}`), EventDate: day,
		Status: "canceled", AsOf: asOf, TMEventIDs: []string{"E1", "E2"}}}); err != nil {
		t.Fatal(err)
	}

	oldUpsert := `
INSERT INTO concerts (dedup_key, data, event_date, updated_at)
SELECT k, d::jsonb, dt, now()
FROM unnest($1::text[], $2::jsonb[], $3::timestamptz[]) AS t(k, d, dt)
ON CONFLICT (dedup_key) DO UPDATE SET
  data       = EXCLUDED.data,
  event_date = EXCLUDED.event_date,
  updated_at = now()
`
	if _, err := pool.Exec(ctx, oldUpsert, []string{"ro", "ro-new"}, [][]byte{[]byte(`{"v":1}`), []byte(`{"v":1}`)}, []time.Time{day, day}); err != nil {
		t.Fatalf("previous release's upsert: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_saved_concerts (user_id, dedup_key, saved_at, artist_ref) VALUES ($1, 'ro-new', now(), NULL)`, user); err != nil {
		t.Fatalf("previous release's save: %v", err)
	}

	// Rolled forward: the next answer repairs both rows.
	if err := UpsertConcerts(ctx, pool, []ConcertRow{
		{DedupKey: "ro", Data: []byte(`{"v":2}`), EventDate: day, AsOf: asOf.Add(time.Minute), TMEventIDs: []string{"E1"}},
		{DedupKey: "ro-new", Data: []byte(`{"v":2}`), EventDate: day, AsOf: asOf, TMEventIDs: []string{"E9"}},
	}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ro", "ro-new"} {
		var v int
		var status *string
		var got *time.Time
		if err := pool.QueryRow(ctx, `SELECT (data->>'v')::int, status, as_of FROM concerts WHERE dedup_key = $1`, k).Scan(&v, &status, &got); err != nil {
			t.Fatal(err)
		}
		if v != 2 || status != nil || got == nil {
			t.Errorf("%s after rolling forward: v=%d status=%v as_of=%v", k, v, status, got)
		}
	}

	// Down and up over filled-in rows keeps every row and save.
	for _, f := range []string{"down", "up"} {
		body, err := os.ReadFile("../../migrations/0033_show_status." + f + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	var rows, saves int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM concerts WHERE dedup_key LIKE 'ro%'), (SELECT count(*) FROM user_saved_concerts WHERE user_id = $1)`, user).Scan(&rows, &saves); err != nil || rows != 2 || saves != 1 {
		t.Errorf("after down and up: %d rows, %d saves, %v", rows, saves, err)
	}
}
