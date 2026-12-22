package db_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	. "github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// Two scans whose batches cross, each listing what the other holds as
// fallback-only, lock the same rows. Taken listed first and fallback-only
// second they take them in opposite orders and Postgres kills one with a
// deadlock; one ordered lock over both kinds makes them take turns (CF-B43b).
func TestUpsertConcertsCrossingBatchesDoNotDeadlock(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	asOf := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	mk := func(key string, listed bool) ConcertRow {
		r := ConcertRow{DedupKey: key, Data: []byte(`{}`), EventDate: asOf.AddDate(0, 3, 0)}
		if listed {
			r.AsOf, r.TMEventIDs = asOf, []string{"ID-" + key}
		} else {
			r.NoListing = true
		}
		return r
	}
	for round := 0; round < 60; round++ {
		a, b := fmt.Sprintf("a%03d", round), fmt.Sprintf("b%03d", round)
		if err := UpsertConcerts(ctx, pool, []ConcertRow{mk(a, true), mk(b, true)}); err != nil {
			t.Fatal(err)
		}
		batches := [][]ConcertRow{
			{mk(a, true), mk(b, false)},
			{mk(a, false), mk(b, true)},
		}
		errs := make([]error, len(batches))
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range batches {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs[i] = UpsertConcerts(ctx, pool, batches[i])
			}()
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
	}
}

// A move onto a row that was itself replaced lands on the live one, and a move
// whose target resolves back to the old key changes nothing (CF-B43b).
func TestMoveSavesResolvesItsTargetInsideTheTransaction(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	at := func(h int) time.Time { return time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC) }
	row := func(key string, h int) ConcertRow {
		return ConcertRow{DedupKey: key, Data: []byte(`{}`), EventDate: at(0).AddDate(0, 3, 0), AsOf: at(h), TMEventIDs: []string{"ID"}}
	}
	if err := UpsertConcerts(ctx, pool, []ConcertRow{row("old", 10), row("mid", 5), row("live", 20)}); err != nil {
		t.Fatal(err)
	}
	u := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce)
		VALUES ($1, $2, 'T', '\x00', '\x00')`, u, "sp-"+u.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_saved_concerts (user_id, dedup_key) VALUES ($1, 'old')`, u); err != nil {
		t.Fatal(err)
	}
	if err := MoveSaves(ctx, pool, "mid", "live", "2027-02-01", at(20)); err != nil {
		t.Fatal(err)
	}
	if err := MoveSaves(ctx, pool, "old", "mid", "2027-03-04", at(11)); err != nil {
		t.Fatal(err)
	}
	var key string
	var sup *string
	if err := pool.QueryRow(ctx, `SELECT dedup_key FROM user_saved_concerts WHERE user_id = $1`, u).Scan(&key); err != nil || key != "live" {
		t.Fatalf("the save is on %q (%v), want live", key, err)
	}
	if err := pool.QueryRow(ctx, `SELECT superseded_by FROM concerts WHERE dedup_key = 'old'`).Scan(&sup); err != nil || sup == nil || *sup != "live" {
		t.Errorf("old is replaced by %v (%v), want live", sup, err)
	}

	// A target that resolves to the old key is no move.
	if err := UpsertConcerts(ctx, pool, []ConcertRow{row("a", 10), row("b", 5)}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE concerts SET superseded_by = 'a' WHERE dedup_key = 'b'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_saved_concerts (user_id, dedup_key) VALUES ($1, 'a')`, u); err != nil {
		t.Fatal(err)
	}
	before := ShowGeneration()
	if err := MoveSaves(ctx, pool, "a", "b", "2027-03-04", at(11)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_saved_concerts WHERE user_id = $1 AND dedup_key = 'a' AND moved_from IS NULL`, u).Scan(&n); err != nil || n != 1 {
		t.Errorf("the save on a changed (%d, %v)", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT superseded_by FROM concerts WHERE dedup_key = 'a'`).Scan(&sup); err != nil || sup != nil {
		t.Errorf("a was replaced by %v (%v)", sup, err)
	}
	if ShowGeneration() != before {
		t.Error("the generation moved for no move")
	}
}
