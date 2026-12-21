package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	. "github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// A newer answer about a replaced row brings it back to every feed, with the
// status unchanged, so the generation has to move for that alone (CF-B43,
// review "Should fix" 3). An older one the guard leaves alone moves nothing.
func TestShowGenerationMovesWhenAReplacedRowComesBack(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	at := func(h int) time.Time { return time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC) }
	row := func(key string, asOf time.Time) ConcertRow {
		return ConcertRow{DedupKey: key, Data: []byte(`{}`), EventDate: at(0).AddDate(0, 3, 0), AsOf: asOf, TMEventIDs: []string{"ID"}}
	}
	if err := UpsertConcerts(ctx, pool, []ConcertRow{row("old", at(1)), row("new", at(5))}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE concerts SET superseded_by = 'new' WHERE dedup_key = 'old'`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		asOf  time.Time
		moves bool
	}{
		{"an answer about the old day older than the one that replaced it", at(3), false},
		{"a newer answer about the old day", at(9), true},
		{"and again, nothing left to clear", at(10), false},
	} {
		before := ShowGeneration()
		if err := UpsertConcerts(ctx, pool, []ConcertRow{row("old", tc.asOf)}); err != nil {
			t.Fatal(err)
		}
		if moved := ShowGeneration() != before; moved != tc.moves {
			t.Errorf("%s: generation moved = %v, want %v", tc.name, moved, tc.moves)
		}
	}
}

// Whether the new row is newer than the old is decided where the old row is
// replaced: an old row another scan has just stored newer is left alone, and its
// saves stay (review "Should fix" 2).
func TestMoveSavesLeavesAnOldRowAloneWhenItsAnswerIsNewer(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	at := func(h int) time.Time { return time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC) }
	row := func(key string, asOf time.Time) ConcertRow {
		return ConcertRow{DedupKey: key, Data: []byte(`{}`), EventDate: at(0).AddDate(0, 3, 0), AsOf: asOf, TMEventIDs: []string{"ID"}}
	}
	if err := UpsertConcerts(ctx, pool, []ConcertRow{row("old", at(10)), row("new", at(5))}); err != nil {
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
	before := ShowGeneration()
	if err := MoveSaves(ctx, pool, "old", "new", "2027-03-04", at(5)); err != nil {
		t.Fatal(err)
	}
	var sup *string
	var onOld int
	if err := pool.QueryRow(ctx, `SELECT superseded_by, (SELECT count(*) FROM user_saved_concerts WHERE dedup_key = 'old') FROM concerts WHERE dedup_key = 'old'`).Scan(&sup, &onOld); err != nil {
		t.Fatal(err)
	}
	if sup != nil || onOld != 1 || ShowGeneration() != before {
		t.Errorf("a newer old row was replaced by an older one: superseded_by=%v, saves left on it=%d, generation moved=%v", sup, onOld, ShowGeneration() != before)
	}
	// Newer than the old row, it moves.
	if err := MoveSaves(ctx, pool, "old", "new", "2027-03-04", at(11)); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT superseded_by FROM concerts WHERE dedup_key = 'old'`).Scan(&sup); err != nil || sup == nil || *sup != "new" {
		t.Errorf("superseded_by = %v (%v), want new", sup, err)
	}
}
