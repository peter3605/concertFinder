package db_test

import (
	"context"
	"os"
	"testing"

	"github.com/peterho/concertfinder/internal/testdb"
)

// Migration 0034 (CF-B45a): up, down and up again, on a database of its own,
// with rows written the way the release before it wrote them.
func TestEventKeyMigrationDownThenUp(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date) VALUES ('old-row', '{}', now())`); err != nil {
		t.Fatalf("a row written without event_key: %v", err)
	}
	var k *string
	if err := pool.QueryRow(ctx, `SELECT event_key FROM concerts WHERE dedup_key = 'old-row'`).Scan(&k); err != nil || k != nil {
		t.Fatalf("event_key of an old row = %v, %v; want NULL", k, err)
	}
	for _, f := range []string{"down", "up"} {
		body, err := os.ReadFile("../../migrations/0034_concert_event_key." + f + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'concerts' AND column_name IN ('event_key', 'tm_lineup')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if (f == "down") != (n == 0) || (f == "up" && n != 2) {
			t.Errorf("after %s the column count is %d", f, n)
		}
		if f == "down" {
			// The release before still writes against the rolled-back schema.
			if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date) VALUES ('mid-row', '{}', now())`); err != nil {
				t.Errorf("a plain insert after down: %v", err)
			}
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM concerts WHERE dedup_key IN ('old-row','mid-row')`).Scan(&n); err != nil || n != 2 {
		t.Errorf("rows after down and up = %d, %v", n, err)
	}
}
