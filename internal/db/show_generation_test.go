package db_test

import (
	"context"
	"testing"
	"time"

	. "github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// db.ShowGeneration is what every cached feed is checked against, so each
// needless move of it empties everyone's cache (CF-B43, fix round 1): it moves
// when a stored status changes, and for nothing else an upsert does.
func TestShowGenerationMovesOnlyWhenAStoredStatusChanges(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	at := func(h int) time.Time { return time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC) }
	row := func(key, status string, asOf time.Time) ConcertRow {
		body := `{}`
		if status != "" {
			body = `{"status":"` + status + `"}`
		}
		return ConcertRow{DedupKey: key, Data: []byte(body), EventDate: at(0).AddDate(0, 3, 0), Status: status, AsOf: asOf, TMEventIDs: []string{"ID" + key}}
	}
	fallback := func(key string) ConcertRow {
		return ConcertRow{DedupKey: key, Data: []byte(`{}`), EventDate: at(0).AddDate(0, 3, 0), AsOf: at(20), NoListing: true}
	}
	if err := UpsertConcerts(ctx, pool, []ConcertRow{row("normal", "", at(5)), row("gone", "canceled", at(5))}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		rows  []ConcertRow
		moves bool
	}{
		{"the same answers again", []ConcertRow{row("normal", "", at(5)), row("gone", "canceled", at(5))}, false},
		{"newer answers saying the same", []ConcertRow{row("normal", "", at(6)), row("gone", "canceled", at(6))}, false},
		{"an older answer the guard rejects", []ConcertRow{row("gone", "", at(4))}, false},
		{"that older answer again, from the next scan", []ConcertRow{row("gone", "", at(4))}, false},
		{"shows nobody has stored", []ConcertRow{row("new", "", at(6)), row("new-gone", "canceled", at(6))}, false},
		{"a fallback-only answer for a canceled show", []ConcertRow{fallback("gone")}, false},
		{"a fallback-only answer for a new show", []ConcertRow{fallback("new-fallback")}, false},
		{"canceled", []ConcertRow{row("normal", "canceled", at(7))}, true},
		{"back to normal", []ConcertRow{row("normal", "", at(8))}, true},
	} {
		before := ShowGeneration()
		if err := UpsertConcerts(ctx, pool, tc.rows); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if moved := ShowGeneration() != before; moved != tc.moves {
			t.Errorf("%s: generation moved = %v, want %v", tc.name, moved, tc.moves)
		}
	}
}

// The listed rows are committed before the fallback's are written. If the
// second write fails, the status is stored all the same, and the retry finds
// nothing left to change, so this is the only chance to tell the cache.
func TestShowGenerationMovesWhenTheStatusIsStoredButALaterWriteFails(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	show := ConcertRow{DedupKey: "show", Data: []byte(`{}`), EventDate: asOf.AddDate(0, 3, 0), AsOf: asOf, TMEventIDs: []string{"ID"}}
	if err := UpsertConcerts(ctx, pool, []ConcertRow{show}); err != nil {
		t.Fatal(err)
	}
	before := ShowGeneration()
	show.Status, show.AsOf = "canceled", asOf.Add(time.Hour)
	broken := ConcertRow{DedupKey: "broken", Data: []byte(`{`), EventDate: asOf, NoListing: true}
	if err := UpsertConcerts(ctx, pool, []ConcertRow{show, broken}); err == nil {
		t.Fatal("setup: the fallback row was meant to fail")
	}
	var status *string
	if err := pool.QueryRow(ctx, `SELECT status FROM concerts WHERE dedup_key = 'show'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status == nil {
		return // rolled back together: nothing was stored, so nothing to tell
	}
	if err := UpsertConcerts(ctx, pool, []ConcertRow{show}); err != nil { // the retry
		t.Fatal(err)
	}
	if ShowGeneration() == before {
		t.Error("the row is stored canceled and the generation never moved, so cached feeds keep showing it as normal")
	}
}
