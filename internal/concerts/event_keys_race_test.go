package concerts

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// The start-up fill runs beside scans, and beside another server's fill. A scan
// locks its rows in dedup_key order (db.UpsertConcerts), so the fill must too:
// if it holds a later row while it waits for an earlier one, the two deadlock,
// and Postgres kills either the scan or the fill.
//
// No timing here: one transaction takes the first row, as a scan does, the fill
// blocks on it, and then none of the later rows may be locked.
func TestFillEventKeysLocksRowsInTheOrderScansDo(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var rows []db.ConcertRow
	for i := 0; i < 300; i++ {
		r, err := RowOf(plainShow(fmt.Sprintf("Band %d", i)))
		if err != nil {
			t.Fatal(err)
		}
		r.EventKey = "" // as the release before 0034 stored it
		rows = append(rows, r)
	}
	if err := db.UpsertConcerts(ctx, pool, rows); err != nil {
		t.Fatal(err)
	}

	scan, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = scan.Rollback(context.Background()) }()
	var first string
	if err := scan.QueryRow(ctx, `SELECT dedup_key FROM concerts ORDER BY dedup_key LIMIT 1 FOR UPDATE`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := FillEventKeys(ctx, pool); done <- err }()

	waiting := false
	for i := 0; i < 1000 && !waiting; i++ {
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> pg_backend_pid() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("the fill never waited for the locked row, so this test shows nothing")
	}
	var free int
	if err := scan.QueryRow(ctx, `SELECT count(*) FROM (
		SELECT 1 FROM concerts WHERE dedup_key > $1 FOR UPDATE SKIP LOCKED) s`, first).Scan(&free); err != nil {
		t.Fatal(err)
	}
	if held := len(rows) - 1 - free; held > 0 {
		t.Errorf("the fill holds %d later rows while waiting for the first: a scan locking in key order deadlocks with it", held)
	}
	if err := scan.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Errorf("fill: %v", err)
	}
}

// A key a scan wrote after the fill read the row stays the scan's.
func TestSetEventKeysLeavesAKeyThatIsAlreadyThere(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	c := plainShow("Raced")
	row, err := RowOf(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertConcerts(ctx, pool, []db.ConcertRow{row}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetEventKeys(ctx, pool, map[string]string{c.DedupKey: "stale"}); err != nil {
		t.Fatal(err)
	}
	if got := keyOfRow(t, pool, c.DedupKey); got == nil || *got != row.EventKey {
		t.Errorf("event_key = %v, want the one the scan stored", got)
	}
}
