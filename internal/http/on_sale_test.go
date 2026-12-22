package http

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
	"github.com/peterho/concertfinder/internal/testdb"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// `sales` in the API, and a changed on-sale time reaching a cached feed
// (CF-B44a, docs/specs/on-sale.md).

// salesByVenue maps each event's venue to its raw sales member, nil when the
// key is absent.
func salesByVenue(t *testing.T, body []byte) map[string]json.RawMessage {
	t.Helper()
	var resp struct {
		Events []map[string]json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	out := map[string]json.RawMessage{}
	for _, e := range resp.Events {
		var venue string
		_ = json.Unmarshal(e["venue"], &venue)
		out[venue] = e["sales"]
	}
	return out
}

func testSales(public time.Time) *concerts.Sales {
	return &concerts.Sales{PublicStart: public, Timezone: "America/New_York",
		Presales: []concerts.Presale{{Name: "Artist Presale", Start: public.Add(-24 * time.Hour)}}}
}

const wantSales = `{"public_start":"2027-01-09T15:00:00Z","presales":[{"name":"Artist Presale","start":"2027-01-08T15:00:00Z"}],"timezone":"America/New_York"}`

func checkSales(t *testing.T, where string, body []byte, with, without string) {
	t.Helper()
	got := salesByVenue(t, body)
	if string(got[with]) != wantSales {
		t.Errorf("%s: sales = %s, want %s", where, got[with], wantSales)
	}
	if sales, ok := got[without]; !ok || sales != nil {
		t.Errorf("%s: the show with nothing known: present %v, sales %s", where, ok, sales)
	}
}

func TestFeedSavedAndDiscoverCarrySales(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	v := &viewer{label: "sales", artistID: "spotify-sales", spotify: true}
	v.userID, v.token = newFeedUser(t, pool, v)
	start := time.Now().Add(20 * 24 * time.Hour).UTC().Truncate(time.Hour)
	mk := func(venue, id string, sales *concerts.Sales) concerts.Concert {
		c := concerts.Concert{
			Artist: concerts.ArtistRef{ID: v.artistID, Name: "Act at " + venue},
			Date:   start, LocalDate: start.Format("2006-01-02"), Venue: venue, City: "Washington", State: "DC",
			Latitude: loc.Latitude, Longitude: loc.Longitude, Sales: sales, AsOf: time.Now().Add(-time.Hour), EventIDs: []string{id},
			Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://tm.example/" + id}},
		}
		c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
		return c
	}
	sold := mk("Sale Hall", "S1", testSales(time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC)))
	plain := mk("Plain Hall", "S2", nil)
	if err := jobs.PersistScanResults(ctx, pool, v.userID, loc, jobs.FallbackLocation(loc), false, []concerts.Concert{sold, plain}, true, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []concerts.Concert{sold, plain} {
		if ok, err := db.SaveConcert(ctx, pool, v.userID, c.DedupKey, 100); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	r := feedRouter(pool, loc)
	for _, path := range []string{"/me/concerts", "/me/saved-concerts"} {
		rec := request(t, r, "GET", path, v.token)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		checkSales(t, path, rec.Body.Bytes(), "Sale Hall", "Plain Hall")
	}

	sell := dcEvent("Selling", discoverNow.Add(30*time.Hour))
	sell.StatusKnown, sell.Timezone = true, "America/New_York"
	sell.PublicStart = time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC)
	sell.Presales = []ticketmaster.Presale{{Name: "Artist Presale", Start: time.Date(2027, 1, 8, 15, 0, 0, 0, time.UTC)}}
	quiet := dcEvent("Quiet", discoverNow.Add(30*time.Hour))
	quiet.Venue.Name = "Quiet Room"
	h, _ := newDiscover([][]byte{blobOf(t, sell, quiet)})
	rec, _ := getDiscover(t, h, "lat=38.9&lng=-77.0")
	if rec.Code != 200 {
		t.Fatalf("discover: %d %s", rec.Code, rec.Body.String())
	}
	checkSales(t, "discover", rec.Body.Bytes(), "9:30 Club", "Quiet Room")
}

func TestCitiesFeedCarriesSales(t *testing.T) {
	e := newFeedCitiesEnv(t)
	id, tok := e.account("")
	city := e.addCity(id, cityPlace, "Baltimore")
	sold := e.show("Selling", 20, "Rock")
	sold.Sales = testSales(time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC))
	// A listing's row: a fallback-only one (no event ID) keeps what is stored.
	sold.EventIDs, sold.AsOf = []string{"CITY1"}, time.Now()
	store(t, e.pool, sold)
	plain := e.show("Quiet", 21, "Rock")
	e.snapshot(id, homePlace, "h:", snapOpts{}, plain)
	e.snapshot(id, concerts.Location{Latitude: city.Latitude, Longitude: city.Longitude, RadiusMiles: city.RadiusMiles}, "c:", snapOpts{}, sold)
	_, rec := e.feed(tok, "?cities=all")
	if rec.Code != 200 {
		t.Fatalf("feed: %d %s", rec.Code, rec.Body.String())
	}
	checkSales(t, "cities=all", rec.Body.Bytes(), "Hall Selling", "Hall Quiet")
}

// A changed on-sale time is read at once; learning one does not empty caches.
func TestACachedFeedShowsAChangedOnSaleAtTheNextRead(t *testing.T) {
	f := newCachedFeed(t)
	now := time.Now()
	first := time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC)
	moved := first.Add(72 * time.Hour)
	at := func(asOf time.Time, sales *concerts.Sales) concerts.Concert {
		c := f.show("", asOf)
		c.Sales = sales
		return c
	}
	public := func() time.Time {
		t.Helper()
		rec := request(t, f.router, "GET", "/me/concerts", f.reader.token)
		var s concerts.Sales
		if raw := salesByVenue(t, rec.Body.Bytes())["Cache Hall"]; raw != nil {
			if err := json.Unmarshal(raw, &s); err != nil {
				t.Fatal(err)
			}
		}
		return s.PublicStart
	}
	f.scan(f.reader, at(now.Add(-3*time.Hour), nil))
	public()
	f.scan(f.scanner, at(now.Add(-2*time.Hour), testSales(first)))
	public()
	if n := f.loads.n.Load(); n != 1 {
		t.Errorf("learning the on-sale time reloaded the rows: %d loads, want 1", n)
	}
	// The learned time reaches the reader with their next snapshot.
	f.scan(f.reader, at(now.Add(-2*time.Hour), testSales(first)))
	if got := public(); !got.Equal(first) {
		t.Fatalf("after the reader's own scan: %v, want %v", got, first)
	}
	f.scan(f.scanner, at(now.Add(-time.Hour), testSales(moved)))
	if got := public(); !got.Equal(moved) {
		t.Errorf("after the on-sale moved: %v, want %v", got, moved)
	}
}
