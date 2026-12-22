package db_test

import (
	"context"
	"testing"
	"time"

	. "github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// Two scans storing one show take turns, and the second compares with what the
// first left, not with what it saw before waiting (CF-B43, fix round 2). Here
// the first cancels the show and the second, newer, restores it: read too
// early, "normal" to "normal" would look like no change and cached feeds would
// keep the cancellation.
func TestShowGenerationSeesWhatAConcurrentScanStored(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	show := ConcertRow{DedupKey: "show", Data: []byte(`{}`), EventDate: asOf.AddDate(0, 3, 0), AsOf: asOf, TMEventIDs: []string{"ID"}}
	if err := UpsertConcerts(ctx, pool, []ConcertRow{show}); err != nil {
		t.Fatal(err)
	}
	first, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(context.Background()) }()
	if _, err := first.Exec(ctx, `UPDATE concerts SET status = 'canceled', as_of = $1 WHERE dedup_key = 'show'`, asOf.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	before := ShowGeneration()
	done := make(chan error, 1)
	go func() {
		again := show
		again.AsOf = asOf.Add(2 * time.Hour)
		done <- UpsertConcerts(ctx, pool, []ConcertRow{again})
	}()
	for waiting := 0; waiting == 0; {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatalf("the second scan never waited for the first: %v", err)
		}
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var status *string
	if err := pool.QueryRow(ctx, `SELECT status FROM concerts WHERE dedup_key = 'show'`).Scan(&status); err != nil || status != nil {
		t.Fatalf("setup: status %v (%v), want normal", status, err)
	}
	if ShowGeneration() == before {
		t.Error("canceled to normal, and the generation did not move")
	}
}
