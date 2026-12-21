package concerts

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// CF-B45a fix round 1: the public page takes artist names from tm_lineup only.

func lineupOf(t *testing.T, pool *pgxpool.Pool, dedup string) []string {
	t.Helper()
	var l []string
	if err := pool.QueryRow(context.Background(), `SELECT tm_lineup FROM concerts WHERE dedup_key = $1`, dedup).Scan(&l); err != nil {
		t.Fatal(err)
	}
	return l
}

func upsert(t *testing.T, pool *pgxpool.Pool, c Concert) {
	t.Helper()
	row, err := RowOf(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertConcerts(context.Background(), pool, []db.ConcertRow{row}); err != nil {
		t.Fatal(err)
	}
}

func TestUpsertStoresTheLineupUnderTheRulesOfTheEventIDs(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	c := show("Spotify Spelling", "2027-03-05", "", t0, "evt-1")
	c.Lineup = []string{"Headliner", `Odd "name", with 'quotes' {and braces}`, "Opener"}
	upsert(t, pool, c)
	if got := lineupOf(t, pool, c.DedupKey); !reflect.DeepEqual(got, c.Lineup) {
		t.Fatalf("stored lineup = %q, want %q in Ticketmaster's order", got, c.Lineup)
	}

	// An older answer leaves the stored one alone.
	older := c
	older.AsOf = t0.Add(-time.Hour)
	older.Lineup = []string{"Stale"}
	upsert(t, pool, older)
	if got := lineupOf(t, pool, c.DedupKey); !reflect.DeepEqual(got, c.Lineup) {
		t.Errorf("an older answer replaced the lineup: %q", got)
	}
	// A listing that names no one does not erase it.
	empty := c
	empty.AsOf = t0.Add(time.Hour)
	empty.Lineup = nil
	upsert(t, pool, empty)
	if got := lineupOf(t, pool, c.DedupKey); !reflect.DeepEqual(got, c.Lineup) {
		t.Errorf("an empty lineup erased the stored one: %q", got)
	}
	// A newer answer replaces it.
	newer := c
	newer.AsOf = t0.Add(2 * time.Hour)
	newer.Lineup = []string{"New Headliner"}
	upsert(t, pool, newer)
	if got := lineupOf(t, pool, c.DedupKey); !reflect.DeepEqual(got, newer.Lineup) {
		t.Errorf("a newer answer did not replace the lineup: %q", got)
	}
	// A fallback-only answer (no Ticketmaster ID) leaves it alone, and writes none of its own.
	fb := plainShow("Spotify Spelling")
	fb.DedupKey = c.DedupKey
	fb.Lineup = []string{"Fallback"}
	upsert(t, pool, fb)
	if got := lineupOf(t, pool, c.DedupKey); !reflect.DeepEqual(got, newer.Lineup) {
		t.Errorf("a fallback answer changed the lineup: %q", got)
	}
	only := plainShow("Fallback Only")
	only.Lineup = []string{"Fallback"}
	upsert(t, pool, only)
	if got := lineupOf(t, pool, only.DedupKey); got != nil {
		t.Errorf("a fallback-only row holds a lineup: %q", got)
	}
}

// The lineup is in its own column, and in no row body.
func TestLineupIsNotInTheSharedRowBody(t *testing.T) {
	c := show("x", "2027-03-05", "", t0, "evt-1")
	c.Lineup = []string{"Secret Lineup Name"}
	row, err := RowOf(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(row.Data), "Secret Lineup Name") || strings.Contains(string(row.Data), "lineup") {
		t.Errorf("the row body carries the lineup: %s", row.Data)
	}
	if !reflect.DeepEqual(row.TMLineup, c.Lineup) {
		t.Errorf("row lineup = %q", row.TMLineup)
	}
}

func TestListingsMergeTheirLineups(t *testing.T) {
	ev := func(id string, names ...string) ticketmaster.Event {
		e := ticketmaster.Event{
			ID: id, Name: "Show", URL: "https://tm.example/" + id, LocalDate: "2027-03-05",
			Start: time.Date(2027, 3, 6, 4, 0, 0, 0, time.UTC),
			Venue: ticketmaster.Venue{Name: "The Room", City: "Portland"},
		}
		for _, n := range names {
			e.Lineup = append(e.Lineup, ticketmaster.Attraction{ID: "a-" + n, Name: n})
		}
		return e
	}
	m := NewMerger()
	m.Add(tmEventToConcert(ev("1", "Alpha", "Beta"), Target{ID: "t", Name: "alpha"}))
	m.Add(tmEventToConcert(ev("2", "Beta", "Gamma"), Target{ID: "t", Name: "alpha"}))
	got := m.All()
	if len(got) != 1 || !reflect.DeepEqual(got[0].Lineup, []string{"Alpha", "Beta", "Gamma"}) {
		t.Fatalf("merged = %+v", got)
	}
	if got[0].Artist.Name != "alpha" {
		t.Errorf("the row's own name changed: %q", got[0].Artist.Name)
	}
}

type fakeStore struct {
	keyless, set atomic.Int32
	setErr       error
	rows         []db.KeylessConcert
}

func (f *fakeStore) Keyless(ctx context.Context, after string, limit int) ([]db.KeylessConcert, error) {
	f.keyless.Add(1)
	var out []db.KeylessConcert
	for _, r := range f.rows {
		if r.DedupKey > after {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeStore) Set(ctx context.Context, keys map[string]string) error {
	f.set.Add(1)
	return f.setErr
}

func oneKeylessRow(t *testing.T) []db.KeylessConcert {
	body, err := EncodeSharedRow(plainShow("Row"))
	if err != nil {
		t.Fatal(err)
	}
	return []db.KeylessConcert{{DedupKey: "k1", Data: body}}
}

// A batch that will not write is tried three times, then logged and left for
// the next start; the fill neither loops on it nor stops.
func TestFillEventKeysGivesUpOnABatchAfterThreeTries(t *testing.T) {
	f := &fakeStore{setErr: errors.New("connection refused"), rows: oneKeylessRow(t)}
	done := make(chan struct{})
	var n int
	var err error
	go func() { n, err = fillEventKeys(context.Background(), f, time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the fill never gave up on a batch that cannot be written")
	}
	if err != nil || n != 0 {
		t.Errorf("fill = %d, %v; want it to go on past the failed batch", n, err)
	}
	if got := f.set.Load(); got != 3 {
		t.Errorf("a failing batch was tried %d times, want 3", got)
	}
}

// The wait between tries ends when the context does.
func TestFillEventKeysWaitIsCancellable(t *testing.T) {
	f := &fakeStore{setErr: errors.New("connection refused"), rows: oneKeylessRow(t)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := fillEventKeys(ctx, f, time.Hour); done <- err }()
	for i := 0; i < 1000 && f.set.Load() == 0; i++ {
		time.Sleep(2 * time.Millisecond)
	}
	if f.set.Load() == 0 {
		t.Fatal("the fill never tried to write")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelling the context did not end the wait")
	}
	if got := f.set.Load(); got != 1 {
		t.Errorf("tried %d times after being cancelled during the first wait", got)
	}
}
