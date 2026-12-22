package http

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
	"github.com/peterho/concertfinder/internal/testdb"
)

// CFI-1: the page is public, so the artist's name on it is Ticketmaster's, never
// the spelling that came out of somebody's Spotify profile. The two differ in
// ordinary use: resolution ignores case, and a resolved attraction is cached for
// good, so an artist renamed on Spotify keeps the old Ticketmaster entry.
func TestShowPageNamesTheArtistAsTicketmasterDoes(t *testing.T) {
	for name, tc := range map[string]struct{ spotify, ticketmaster string }{
		"case differs":       {"kelly band", "Kelly Band"},
		"renamed on Spotify": {"mkb", "Machine Kelly Band"},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Isolated(t, "../../migrations")
			ctx := context.Background()
			loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
			day := time.Now().Add(20 * 24 * time.Hour).UTC().Format("2006-01-02")
			stub := newTMStub(t, map[string][]tmShow{"K8vKELLY": {{
				artist: tc.ticketmaster, venue: "Black Cat", city: "Washington", localDate: day,
				lat: loc.Latitude, lng: loc.Longitude,
			}}})
			const spotifyID = "4tZwfgrHOc3mvqYlEYSvVi"
			if err := db.UpsertArtistResolution(ctx, pool, db.ArtistResolution{
				SpotifyArtistID: spotifyID, TicketmasterAttractionID: "K8vKELLY",
			}); err != nil {
				t.Fatal(err)
			}
			// What a Spotify user's scan does with one profile artist.
			found, err := concerts.Search(ctx, concerts.SearchDeps{Pool: pool, TM: stub.client(), CacheTTL: time.Hour, Parallelism: 1},
				[]concerts.Target{{ID: spotifyID, Name: tc.spotify, Score: 1}}, loc)
			if err != nil || len(found) != 1 {
				t.Fatalf("scan found %d shows, err %v", len(found), err)
			}
			userID, _ := newPicksUser(t, pool, loc)
			if err := jobs.PersistScanResults(ctx, pool, userID, loc, jobs.FallbackLocation(loc), false, found, true, nil); err != nil {
				t.Fatal(err)
			}

			r, _ := showRouter(pool, nil)
			rec := fetch(r, http.MethodGet, concerts.EventKey(day, "Black Cat", "Washington"))
			if rec.Code != 200 {
				t.Fatalf("status %d", rec.Code)
			}
			body := rec.Body.String()
			if strings.Contains(body, tc.spotify) {
				t.Errorf("the public page prints the Spotify profile's name %q", tc.spotify)
			}
			if !strings.Contains(body, tc.ticketmaster+"</li>") {
				t.Errorf("the page does not list the act as Ticketmaster's %q", tc.ticketmaster)
			}
		})
	}
}
