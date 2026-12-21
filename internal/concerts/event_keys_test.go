package concerts

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// CF-B45a: the share page finds a show by its event key, so every stored row
// needs one: new rows from the upsert, old rows from the start-up fill.

func keyOfRow(t *testing.T, pool *pgxpool.Pool, dedup string) *string {
	t.Helper()
	var k *string
	if err := pool.QueryRow(context.Background(), `SELECT event_key FROM concerts WHERE dedup_key = $1`, dedup).Scan(&k); err != nil {
		t.Fatal(err)
	}
	return k
}

func plainShow(artist string) Concert {
	c := Concert{
		Artist: ArtistRef{Name: artist}, Date: time.Date(2027, 3, 5, 20, 0, 0, 0, time.FixedZone("PST", -8*3600)),
		LocalDate: "2027-03-05", Venue: "The Room", City: "Portland", Links: []TicketLink{},
	}
	c.DedupKey = DedupKey(artist, c.LocalDay(), c.Venue, c.City)
	return c
}

func TestUpsertWritesTheEventKey(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	listed := show("Listed", "2027-03-05", "", t0, "evt-1")
	fallback := plainShow("Fallback Only") // no Ticketmaster ID: the unlisted path
	for _, c := range []Concert{listed, fallback} {
		row, err := RowOf(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.UpsertConcerts(ctx, pool, []db.ConcertRow{row}); err != nil {
			t.Fatal(err)
		}
		want := EventKey(c.LocalDay(), c.Venue, c.City)
		if got := keyOfRow(t, pool, c.DedupKey); got == nil || *got != want {
			t.Errorf("%s: event_key = %v, want %s", c.Artist.Name, got, want)
		}
	}
	// A writer that sets no key (an older test, a row built by hand) leaves the stored one.
	row, _ := RowOf(listed)
	row.EventKey = ""
	if err := db.UpsertConcerts(ctx, pool, []db.ConcertRow{row}); err != nil {
		t.Fatal(err)
	}
	if got := keyOfRow(t, pool, listed.DedupKey); got == nil {
		t.Error("an upsert without a key erased it")
	}
}

func TestFillEventKeysKeysOldRowsAndRunsTwiceHarmlessly(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	old := plainShow("Old Row")
	body, err := EncodeSharedRow(old)
	if err != nil {
		t.Fatal(err)
	}
	// Written before the column existed (no key), more than one batch of them, with a
	// body that will never decode in the middle.
	if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date)
		SELECT 'old-' || lpad(g::text, 5, '0'), $1::jsonb, now() FROM generate_series(1, $2) g`, body, eventKeyFillBatch*2+7); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date) VALUES ('old-00100x', '"not a show"', now()), ('old-00200x', '{}', now())`); err != nil {
		t.Fatal(err)
	}
	want := EventKey(old.LocalDay(), old.Venue, old.City)

	n, err := FillEventKeys(ctx, pool)
	if err != nil || n != eventKeyFillBatch*2+7 {
		t.Fatalf("first fill = %d, %v", n, err)
	}
	var wrong, missing int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE event_key <> $1), count(*) FILTER (WHERE event_key IS NULL) FROM concerts`, want).Scan(&wrong, &missing); err != nil {
		t.Fatal(err)
	}
	if wrong != 0 || missing != 2 {
		t.Errorf("wrong keys %d, unkeyed %d; want 0 and the two unreadable bodies", wrong, missing)
	}
	// Same key as the one RowOf stores for the same show.
	row, _ := RowOf(old)
	if row.EventKey != want {
		t.Errorf("fill and RowOf disagree: %s vs %s", want, row.EventKey)
	}
	if n, err := FillEventKeys(ctx, pool); err != nil || n != 0 {
		t.Errorf("second fill = %d, %v; want nothing to do", n, err)
	}
}

// A fill that fails is logged and returns: nothing in it can stop the server.
func TestFillEventKeysFailureDoesNotStopTheServer(t *testing.T) {
	old := eventKeyFillWait
	eventKeyFillWait = time.Millisecond
	t.Cleanup(func() { eventKeyFillWait = old })
	pool := testdb.Isolated(t, "../../migrations")
	pool.Close()
	if _, err := FillEventKeys(context.Background(), pool); err == nil {
		t.Fatal("expected an error from a closed pool")
	}
	fillAndLog(context.Background(), pool) // returns; the process is still here
}
