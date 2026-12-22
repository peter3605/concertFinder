package jobs

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// A scan merges twice: artist listings and genre listings each on their own,
// then the two results together. The second merge must still know what each
// event ID said and when (CF-B43): the show below has a live event and a VIP
// package, Ticketmaster canceled the package first and then the show, and the
// newest answer about both is canceled.
func TestAStatusSurvivesTheMergeOfArtistAndGenreResults(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 45.5, Longitude: -122.5, RadiusMiles: 50}
	ev := func(id, status string) ticketmaster.Event {
		return ticketmaster.Event{
			ID: id, Name: "Twice Merged", URL: "https://tm.example/" + id, Status: status, StatusKnown: true,
			Start: time.Date(2027, 3, 5, 3, 0, 0, 0, time.UTC), LocalDate: "2027-03-04",
			Venue:  ticketmaster.Venue{Name: "The Room", City: "Portland", Latitude: loc.Latitude, Longitude: loc.Longitude},
			Lineup: []ticketmaster.Attraction{{ID: "att", Name: "Twice Merged"}},
		}
	}
	cache := func(key string, age time.Duration, evs ...ticketmaster.Event) {
		t.Helper()
		blob, err := json.Marshal(evs)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SaveCachedConcerts(ctx, pool, key, blob); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE concert_cache SET fetched_at = $2 WHERE cache_key = $1`, key, time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	genreKey := concerts.GenreCacheKey("g1", concerts.GenreCell(loc))
	artistKey := strings.Replace(concerts.GenreCacheKey("g1", loc), "genre-g1", "tm:att", 1)
	cache(artistKey, 5*time.Hour, ev("SHOW", ""), ev("VIP", concerts.StatusCanceled))
	cache(genreKey, time.Hour, ev("SHOW", concerts.StatusCanceled))

	deps := concerts.SearchDeps{Pool: pool} // no Ticketmaster client: a cache miss would panic
	genreFound, _, genreErr := concerts.SearchGenres(ctx, deps, []concerts.GenreTarget{{ID: "g1", Name: "Rock"}}, loc)
	found, err := concerts.Search(ctx, deps, []concerts.Target{{ID: "tm:att", Name: "Twice Merged", AttractionID: "att"}}, loc)
	if err != nil || genreErr != nil || len(found) != 1 || len(genreFound) != 1 {
		t.Fatalf("setup: artist %d (%v), genre %d (%v)", len(found), err, len(genreFound), genreErr)
	}
	if found[0].Status != "" || genreFound[0].Status != concerts.StatusCanceled {
		t.Fatalf("setup: artist %q, genre %q", found[0].Status, genreFound[0].Status)
	}
	merged, err := mergeGenreResults(found, nil, genreFound, nil)
	if err != nil || len(merged) != 1 {
		t.Fatalf("merged %d, %v", len(merged), err)
	}
	if merged[0].Status != concerts.StatusCanceled {
		t.Errorf("status = %q, want canceled: SHOW is canceled in the newer listing and VIP in the only one that has it", merged[0].Status)
	}
}
