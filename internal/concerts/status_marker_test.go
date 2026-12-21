package concerts

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// A listing cached by the release before this one has no mark that its status
// was read (CF-B43, review blocker 2). It must not vote and must not give a row
// a time, or the first fresh listing after the deploy would look like a change
// and announce every old cancellation to whoever saved the show.

func oldCachedListing(e *movedEnv, id string) ticketmaster.Event {
	e.t.Helper()
	ev := listing(id, "", time.Time{})
	ev.StatusKnown = false // what the last release wrote
	loc := Location{Latitude: 45.5, Longitude: -122.6, RadiusMiles: 50}
	blob, err := json.Marshal([]ticketmaster.Event{ev})
	if err != nil {
		e.t.Fatal(err)
	}
	key := cacheKey(CachePrefixTicketmaster, "sp-old", loc)
	if err := db.SaveCachedConcerts(e.ctx, e.pool, key, blob); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `UPDATE concert_cache SET fetched_at = $2 WHERE cache_key = $1`, key, time.Now().Add(-2*time.Hour)); err != nil {
		e.t.Fatal(err)
	}
	evs, err := loadOrFetchTM(e.ctx, SearchDeps{Pool: e.pool, CacheTTL: DefaultCacheTTL}, "sp-old", "att", loc)
	if err != nil || len(evs) != 1 {
		e.t.Fatalf("cached listing: %d, %v", len(evs), err)
	}
	return evs[0]
}

func TestAListingCachedBeforeStatusExistedGivesNoTimeAndNoVote(t *testing.T) {
	e := newMovedEnv(t)
	ev := oldCachedListing(e, "OLD")
	if !ev.AsOf.IsZero() {
		t.Errorf("an unmarked cached listing was given a time: %v", ev.AsOf)
	}
	c := tmEventToConcert(ev, target)
	if c.voted || !c.AsOf.IsZero() {
		t.Errorf("voted=%v asOf=%v for an unmarked listing", c.voted, c.AsOf)
	}
	// A canceled one beside it decides, whichever comes first.
	canceled := show("The Band", "2027-03-04", StatusCanceled, t2, "OTHER")
	for _, order := range [][]Concert{{c, canceled}, {canceled, c}} {
		if got := mergeAll(order...); got.Status != StatusCanceled || !got.AsOf.Equal(t2) {
			t.Errorf("merged: status %q as_of %v, want canceled as of t2", got.Status, got.AsOf)
		}
	}
	row, err := RowOf(c, t3)
	if err != nil || !row.AsOf.IsZero() {
		t.Errorf("row as_of = %v (%v), want none: it is stored as null", row.AsOf, err)
	}
}

// Over a row nobody knew the status of, learning it is not news: the status is
// stored and shown, status_changed_at is left alone. After a listing that said
// "normal" and meant it, a cancellation is news.
func TestTheFirstStatusLearnedOverARowWithNoAsOfIsNotAChange(t *testing.T) {
	e := newMovedEnv(t)
	const day = "2027-03-04"

	// Stored by the last release's scan: no status, no as_of. Then the old
	// cached listing, read by this release, stored again: still nothing known.
	old := tmEventToConcert(oldCachedListing(e, "OLD"), target)
	old.DedupKey = DedupKey(old.Artist.Name, old.LocalDay(), old.Venue, old.City)
	e.store(old)
	if got := e.row(old); got.asOf != nil || got.changed != nil {
		t.Fatalf("an unmarked listing gave the row as_of %v, changed %v", got.asOf, got.changed)
	}

	// Ticketmaster now says canceled: a labelled show, not an announcement.
	gone := show("The Band", day, StatusCanceled, t2, "OLD")
	gone.DedupKey = old.DedupKey
	e.store(gone)
	if got := e.row(old); got.status != StatusCanceled || got.changed != nil || got.asOf == nil {
		t.Errorf("after the first cancellation: %+v, want canceled, status_changed_at null, dated", got)
	}

	// A listing that said normal, then canceled: that is a change.
	known := show("Known Band", day, "", t1, "KNOWN")
	e.store(known)
	if got := e.row(known); got.changed != nil || got.asOf == nil {
		t.Fatalf("known normal: %+v", got)
	}
	e.store(show("Known Band", day, StatusCanceled, t2, "KNOWN"))
	if got := e.row(known); got.status != StatusCanceled || got.changed == nil {
		t.Errorf("known normal, then canceled: %+v, want status_changed_at set", got)
	}
}
