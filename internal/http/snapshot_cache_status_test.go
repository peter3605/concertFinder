package http

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
	"github.com/peterho/concertfinder/internal/testdb"
)

// The feed with the SnapshotCache on, as main.go runs it (feedRouter leaves it
// off). The cache is keyed on the reader's own computed_at, and since CF-B43
// another person's scan changes what a stored row says without moving that.
func TestCachedFeedShowsAChangeAnotherPersonsScanStored(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	reader := &viewer{label: "reader", artistID: "spotify-reader", spotify: true}
	reader.userID, reader.token = newFeedUser(t, pool, reader)
	scanner := &viewer{label: "scanner", artistID: "spotify-scanner", spotify: true}
	scanner.userID, scanner.token = newFeedUser(t, pool, scanner)

	h := &ConcertsHandler{Pool: pool, FallbackLocation: loc, SnapshotStaleAfter: 6 * time.Hour, SnapshotCache: NewSnapshotCache(10)}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		r.Get("/concerts", h.Get)
	})

	start := time.Now().Add(20 * 24 * time.Hour).UTC().Truncate(time.Hour)
	mk := func(venue, status string, start, asOf time.Time) concerts.Concert {
		c := concerts.Concert{
			Artist: concerts.ArtistRef{ID: "x", Name: "Act"}, Date: start, LocalDate: start.Format("2006-01-02"),
			Venue: venue, City: "Washington", State: "DC", Latitude: loc.Latitude, Longitude: loc.Longitude,
			Status: status, AsOf: asOf, EventIDs: []string{"ID-" + strings.ReplaceAll(venue, " ", "")},
			Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://tm.example/x"}},
		}
		c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
		return c
	}
	persist := func(v *viewer, cs ...concerts.Concert) {
		t.Helper()
		if err := jobs.PersistScanResults(ctx, pool, v.userID, loc, jobs.FallbackLocation(loc), false, cs, true, nil); err != nil {
			t.Fatal(err)
		}
	}
	feed := func() map[string]statusEvent {
		t.Helper()
		rec := request(t, r, "GET", "/me/concerts", reader.token)
		if rec.Code != 200 {
			t.Fatalf("feed: %d %s", rec.Code, rec.Body.String())
		}
		return decodeEvents(t, rec.Body.Bytes())
	}

	before := time.Now().Add(-2 * time.Hour)
	after := time.Now().Add(-time.Hour)
	moves := mk("Move Hall", "", start, before)
	persist(reader, mk("Cancel Hall", "", start, before), moves)
	if ok, err := db.SaveConcert(ctx, pool, reader.userID, moves.DedupKey, 100); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if evs := feed(); len(evs) != 2 { // warms the cache
		t.Fatalf("feed before = %+v", evs)
	}

	newStart := start.Add(14 * 24 * time.Hour)
	persist(scanner, mk("Cancel Hall", concerts.StatusCanceled, start, after), mk("Move Hall", "", newStart, after))

	evs := feed()
	if got := evs["Cancel Hall"].Status; got != concerts.StatusCanceled {
		t.Errorf("the stored row is canceled, the reader's feed says %q", got)
	}
	if got, ok := evs["Move Hall"]; ok && got.LocalDate == start.Format("2006-01-02") {
		t.Errorf("the feed still lists the replaced date %s", got.LocalDate)
	}

	// The reader's own scan ends it, whatever the cache held.
	persist(reader, mk("Cancel Hall", concerts.StatusCanceled, start, after), mk("Move Hall", "", newStart, after))
	evs = feed()
	if evs["Cancel Hall"].Status != concerts.StatusCanceled || evs["Move Hall"].LocalDate != newStart.Format("2006-01-02") {
		t.Errorf("after the reader's own scan the feed is still stale: %+v", evs)
	}
}
