package concerts

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// Older answers and newer ones meeting inside one scan, in the listing cache
// and in the discover view (CF-B43, tester). The upsert's as_of guard only sees
// the merged row, so it cannot help with any of these.

// One Ticketmaster event reaches a scan twice when an artist's own listing and
// a genre listing both hold it, each cached at its own time. The older copy
// must not undo what the newer one says about the very same event.
func TestAnOlderListingOfTheSameEventDoesNotUndoANewerStatus(t *testing.T) {
	e := newMovedEnv(t)
	const day = "2027-03-04"
	id := uid("EV")

	// Another person's scan has stored the cancellation.
	e.store(show("Same Event", day, StatusCanceled, t1, id))

	// This scan: the artist listing cached before it, the genre listing after.
	m := NewMerger()
	m.Add(show("Same Event", day, "", t0, id))
	m.Add(show("Same Event", day, StatusCanceled, t2, id))
	merged := m.All()[0]
	if merged.Status != StatusCanceled {
		t.Errorf("event %s: normal at t0, canceled at t2, merged status = %q, want canceled", id, merged.Status)
	}
	e.store(merged)
	if got := e.row(merged); got.status != StatusCanceled {
		t.Errorf("stored canceled (as of t1) was overwritten with %q from a listing as of t0 (row now claims as_of %v)", got.status, got.asOf)
	}
}

// A cached listing is as old as its cache row, for artists and for genres.
func TestCachedListingsCarryTheirFetchTime(t *testing.T) {
	e := newMovedEnv(t)
	loc := Location{Latitude: 45.5, Longitude: -122.6, RadiusMiles: 50}
	blob, err := json.Marshal([]ticketmaster.Event{listing("cached", StatusCanceled, time.Time{})})
	if err != nil {
		t.Fatal(err)
	}
	fetched := time.Now().Add(-5 * time.Hour).UTC().Truncate(time.Second)
	artistKey := cacheKey(CachePrefixTicketmaster, "sp-cached", loc)
	genreKey := GenreCacheKey("g1", loc)
	for _, k := range []string{artistKey, genreKey} {
		if err := db.SaveCachedConcerts(e.ctx, e.pool, k, blob); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(e.ctx, `UPDATE concert_cache SET fetched_at = $2 WHERE cache_key = $1`, k, fetched); err != nil {
			t.Fatal(err)
		}
	}
	d := SearchDeps{Pool: e.pool, CacheTTL: DefaultCacheTTL} // no client: a miss would panic
	evs, err := loadOrFetchTM(e.ctx, d, "sp-cached", "att", loc)
	if err != nil || len(evs) != 1 || !evs[0].AsOf.Equal(fetched) {
		t.Errorf("artist listing: %+v, %v; want AsOf %v", evs, err, fetched)
	}
	gevs, _, err := loadOrFetchGenre(e.ctx, d, "g1", loc)
	if err != nil || len(gevs) != 1 || !gevs[0].AsOf.Equal(fetched) {
		t.Errorf("genre listing: %+v, %v; want AsOf %v", gevs, err, fetched)
	}
}

// Discover reads up to seven days of cache rows, newest first
// (db.ScanCachedConcerts). An event canceled in the newest one is canceled,
// whatever last week's copy of the same event says.
func TestDiscoverIsNotFooledByAnOlderCopyOfACanceledEvent(t *testing.T) {
	e := newMovedEnv(t)
	mk := func(status string) []byte {
		ev := listing("same-event", status, time.Time{})
		ev.Venue.Latitude, ev.Venue.Longitude = 45.5, -122.6
		ev.Lineup = []ticketmaster.Attraction{{ID: "att", Name: "Gone Band"}}
		b, err := json.Marshal([]ticketmaster.Event{ev})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for k, row := range map[string]struct {
		blob []byte
		age  time.Duration
	}{
		"tm:newer": {mk(StatusCanceled), time.Hour},
		"tm:older": {mk(""), 72 * time.Hour},
	} {
		if err := db.SaveCachedConcerts(e.ctx, e.pool, k, row.blob); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(e.ctx, `UPDATE concert_cache SET fetched_at = $2 WHERE cache_key = $1`, k, time.Now().Add(-row.age)); err != nil {
			t.Fatal(err)
		}
	}
	blobs, err := db.ScanCachedConcerts(e.ctx, e.pool, CachePrefixTicketmaster, 7*24*time.Hour, 100)
	if err != nil || len(blobs) != 2 {
		t.Fatalf("%d blobs, %v", len(blobs), err)
	}
	if got := FromCachedTicketmaster(blobs, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)); len(got) != 0 {
		t.Errorf("a canceled show is in discover, from a three-day-old copy of the same event: %+v", got[0].Artist)
	}
}
