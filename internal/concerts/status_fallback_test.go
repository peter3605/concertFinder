package concerts

import (
	"strings"
	"testing"

	"github.com/peterho/concertfinder/internal/db"
)

// A scan's answer from the fallback chain says nothing about status (CF-B43):
// a canceled show that only the fallback finds this time stays canceled, with
// its IDs, and a replaced row stays replaced.
func TestAFallbackOnlyAnswerKeepsStoredStatusIDsAndReplacement(t *testing.T) {
	e := newMovedEnv(t)
	const day = "2027-03-04"
	id := uid("EV")
	listed := show("Fallback Band", day, StatusCanceled, t1, id)
	e.store(listed)
	before := e.row(listed)
	if before.status != StatusCanceled {
		t.Fatalf("setup: status %q", before.status)
	}

	// The same show from the fallback: no listing, so no vote, ID or as_of.
	fb := listed
	fb.Status, fb.voted, fb.AsOf, fb.EventIDs = "", false, t3, nil
	e.store(fb)

	got := e.row(listed)
	if got.status != StatusCanceled {
		t.Errorf("status = %q after a fallback-only answer, want canceled", got.status)
	}
	if !strings.Contains(got.body, `"status": "canceled"`) {
		t.Errorf("the stored body lost the status: %s", got.body)
	}
	if len(got.ids) != 1 || got.ids[0] != id {
		t.Errorf("tm_event_ids = %v, want [%s]", got.ids, id)
	}
	if got.changed == nil || !got.changed.Equal(*before.changed) {
		t.Errorf("status_changed_at moved: %v -> %v", before.changed, got.changed)
	}

	// A replaced row stays replaced.
	moved := show("Fallback Band", "2027-04-01", "", t2, id)
	e.store(moved)
	if e.row(listed).supersededBy == "" {
		t.Fatal("setup: the old row was not replaced")
	}
	e.store(fb)
	if e.row(listed).supersededBy == "" {
		t.Error("a fallback-only answer cleared superseded_by")
	}
}

// A show only the fallback chain knows, stored for the first time: an ordinary
// normal row, readable by the feed, that a later Ticketmaster answer updates.
func TestAFallbackOnlyShowNobodyHasStoredIsInsertedNormally(t *testing.T) {
	e := newMovedEnv(t)
	c := Concert{Artist: ArtistRef{Name: "Small Band"}, Date: t3.AddDate(0, 3, 0), LocalDate: "2027-03-01",
		Venue: "The Room", City: "Portland", Links: []TicketLink{{Source: SourceOfficial, URL: "https://band.example/show"}}}
	c.DedupKey = DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	listed := show("Beside It", "2027-03-01", StatusPostponed, t1, uid("EV"))
	e.store(c, listed) // one scan, both kinds of row

	got := e.row(c)
	if got.status != "" || got.changed != nil || len(got.ids) != 0 || got.supersededBy != "" || got.asOf != nil {
		t.Errorf("stored row = %+v, want normal, no IDs, not replaced, no as_of", got)
	}
	if e.row(listed).status != StatusPostponed {
		t.Errorf("the Ticketmaster row beside it = %+v", e.row(listed))
	}
	blobs, err := db.GetConcertsByDedupKeys(e.ctx, e.pool, []string{c.DedupKey})
	if err != nil || len(blobs) != 1 {
		t.Fatalf("the feed's read: %d rows, %v", len(blobs), err)
	}
	back, err := AssembleByKey([]string{c.DedupKey}, blobs)
	if err != nil || len(back) != 1 || back[0].Artist.Name != "Small Band" || back[0].LocalDay() != "2027-03-01" ||
		!back[0].Date.Equal(c.Date) || len(back[0].Links) != 1 || back[0].Status != "" {
		t.Errorf("read back = %+v, %v", back, err)
	}

	// Its as_of is null, the oldest answer there is, so a listing of any age
	// fills it. The status is stored but is not news: nothing known before it.
	id := uid("EV")
	e.store(show("Small Band", "2027-03-01", StatusCanceled, t1.AddDate(-1, 0, 0), id))
	if got := e.row(c); got.status != StatusCanceled || got.changed != nil || got.asOf == nil || len(got.ids) != 1 || got.ids[0] != id {
		t.Errorf("after Ticketmaster lists it canceled: %+v", got)
	}
}
