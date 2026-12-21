package http

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
)

// Tester's checks for CF-B47b, beyond the implementer's cities_feed_test.go.

// withCache mounts a second router on the same database whose handler holds a
// SnapshotCache, so the cached path is driven by the same requests.
func (e *feedCitiesEnv) withCache() func(tok, query string) *httptest.ResponseRecorder {
	h := &ConcertsHandler{Pool: e.pool, FallbackLocation: homePlace, SnapshotStaleAfter: time.Hour, SnapshotCache: NewSnapshotCache(50)}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(e.pool))
		r.Get("/concerts", h.Get)
	})
	return func(tok, query string) *httptest.ResponseRecorder {
		e.t.Helper()
		saved := e.r
		e.r = r
		defer func() { e.r = saved }()
		return e.do(tok, "GET", "/me/concerts"+query, "")
	}
}

func artistsOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var resp concertsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, ev := range resp.Events {
		for _, a := range ev.Acts {
			names = append(names, a.Artist.Name+"="+a.Artist.ID)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// One city's cached read never answers for another, for "all" or for the
// parameterless feed; a rescan of a non-home city reaches "all"; and two
// accounts with the same places never share an entry.
func TestFeedCitiesSnapshotCacheKeepsSelectionsApart(t *testing.T) {
	e := newFeedCitiesEnv(t)
	cached := e.withCache()
	user, tok := e.account("")
	b := e.addCity(user, cityPlace, "Baltimore")
	h, bs := e.show("HomeShow", 10, "rock"), e.show("BShow", 11, "rock")
	e.snapshot(user, homePlace, "u1:", snapOpts{}, h)
	e.snapshot(user, cityPlace, "u1:", snapOpts{age: 10 * time.Minute}, bs)

	other, otherTok := e.account("")
	e.addCity(other, cityPlace, "Baltimore")
	o := e.show("OtherShow", 12, "jazz")
	e.snapshot(other, homePlace, "u2:", snapOpts{}, o)
	e.snapshot(other, cityPlace, "u2:", snapOpts{}, o)

	want := map[string]string{
		"":                       "HomeShow=u1:HomeShow",
		"?city=home":             "HomeShow=u1:HomeShow",
		"?city=" + b.ID.String(): "BShow=u1:BShow",
		"?cities=all":            "BShow=u1:BShow,HomeShow=u1:HomeShow",
	}
	order := []string{"?city=" + b.ID.String(), "", "?cities=all", "?city=home", "?cities=all", "", "?city=" + b.ID.String()}
	for round := 0; round < 2; round++ {
		for _, q := range order {
			if got := artistsOf(t, cached(tok, q)); got != want[q] {
				t.Errorf("round %d %q: got %s, want %s", round, q, got, want[q])
			}
			if q == "?city="+b.ID.String() {
				if rec := cached(otherTok, q); rec.Code != 404 {
					t.Errorf("other account read our city: %d", rec.Code)
				}
			} else if got := artistsOf(t, cached(otherTok, q)); got != "OtherShow=u2:OtherShow" {
				t.Errorf("other account %q: got %s", q, got)
			}
		}
	}

	// The parameterless body is the same from the cache (twice) as without one.
	plain := e.do(tok, "GET", "/me/concerts", "").Body.String()
	for i := 0; i < 2; i++ {
		if got := cached(tok, "").Body.String(); got != plain {
			t.Errorf("cached parameterless body differs:\n%s\nvs\n%s", got, plain)
		}
	}

	// A newer scan of the second city (only) reaches "all" through the cache.
	bs2 := e.show("BShowNew", 13, "rock")
	e.snapshot(user, cityPlace, "u1:", snapOpts{}, bs, bs2)
	if got := artistsOf(t, cached(tok, "?cities=all")); got != "BShow=u1:BShow,BShowNew=u1:BShowNew,HomeShow=u1:HomeShow" {
		t.Errorf("all after B rescan: %s", got)
	}
	if got := artistsOf(t, cached(tok, "")); got != "HomeShow=u1:HomeShow" {
		t.Errorf("home after B rescan: %s", got)
	}
}

// Two acts of one night at one venue, one found by home and one by the second
// city, are one event with both city_ids, and the venue facet counts one, as a
// click on it returns.
func TestFeedCitiesActsFromTwoCitiesFormOneEvent(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("")
	b := e.addCity(user, cityPlace, "Baltimore")
	start := time.Now().UTC().AddDate(0, 0, 9).Truncate(time.Hour)
	mk := func(artist, genre string) concerts.Concert {
		c := concerts.Concert{
			Artist: concerts.ArtistRef{Name: artist}, Date: start, LocalDate: start.Format("2006-01-02"),
			Venue: "Fest Grounds", City: "Midway", State: "MD", Country: "US",
			Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/fest"}},
		}
		c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
		store(t, e.pool, c)
		c.Artist.Genres = []string{genre}
		return c
	}
	x, y := mk("ActX", "rock"), mk("ActY", "jazz")
	e.snapshot(user, homePlace, "h:", snapOpts{}, x)
	e.snapshot(user, cityPlace, "b:", snapOpts{}, y)

	resp, rec := e.feed(tok, "?cities=all")
	if rec.Code != 200 || resp.Count != 1 || len(resp.Events) != 1 || len(resp.Events[0].Acts) != 2 {
		t.Fatalf("want one event of two acts: %s", rec.Body.String())
	}
	if got := strings.Join(resp.Events[0].CityIDs, ","); got != "home,"+b.ID.String() {
		t.Errorf("city_ids = %s", got)
	}
	if len(resp.Facets.Venues) != 1 || resp.Facets.Venues[0].Count != 1 {
		t.Errorf("venue facets = %+v", resp.Facets.Venues)
	}
	clicked, _ := e.feed(tok, "?cities=all&venue=Fest%20Grounds")
	if clicked.Count != 1 {
		t.Errorf("venue click returned %d, want 1", clicked.Count)
	}
	for _, f := range resp.Facets.Genres {
		c, _ := e.feed(tok, "?cities=all&genre="+f.Value)
		if c.Count != f.Count {
			t.Errorf("genre %s facet %d, click %d", f.Value, f.Count, c.Count)
		}
	}
}

// A Spotify account's extra cities are never read, scanned or refreshed, even
// when a row and a snapshot for one exist.
func TestSpotifyAccountCitiesNeverReadOrScanned(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("sp-")
	c := e.addCity(user, cityPlace, "Baltimore")
	e.snapshot(user, cityPlace, "x:", snapOpts{}, e.show("CityShow", 10, "rock"))
	// Home has no snapshot: the feed enqueues home and nothing else.
	resp, rec := e.feed(tok, "?cities=all")
	if rec.Code != 200 || resp.Count != 0 || len(resp.Cities) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "CityShow") || strings.Contains(rec.Body.String(), c.ID.String()) {
		t.Errorf("Spotify account saw its city: %s", rec.Body.String())
	}
	if j := e.scanJobs(user); len(j) != 1 || j["38.9172"] != 1 {
		t.Errorf("feed enqueued %v, want home only", j)
	}
	if _, err := e.pool.Exec(context.Background(), `DELETE FROM river_job`); err != nil {
		t.Fatal(err)
	}
	if rec := e.do(tok, "POST", "/me/concerts/refresh?cities=all", ""); rec.Code != 202 {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body.String())
	}
	if j := e.scanJobs(user); len(j) != 1 || j["38.9172"] != 1 {
		t.Errorf("refresh enqueued %v, want home only", j)
	}
	for _, path := range []string{"GET /me/concerts", "POST /me/concerts/refresh"} {
		m, p, _ := strings.Cut(path, " ")
		if rec := e.do(tok, m, p+"?city="+c.ID.String(), ""); rec.Code != 404 {
			t.Errorf("%s city=<own id> for a Spotify account: %d, want 404", path, rec.Code)
		}
	}
}

// Top level over several cities: computed_at is the oldest read and
// genre_horizon the earliest (spec, "Also").
func TestFeedCitiesTopLevelComputedAtAndHorizon(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("")
	e.addCity(user, cityPlace, "Baltimore")
	older := time.Now().Add(-40 * time.Minute).UTC().Truncate(time.Second)
	newer := time.Now().Add(-5 * time.Minute).UTC().Truncate(time.Second)
	for _, s := range []struct {
		loc     concerts.Location
		at      time.Time
		horizon string
	}{{homePlace, newer, "2027-03-01"}, {cityPlace, older, "2027-02-01"}} {
		if err := db.UpsertConcertSnapshot(context.Background(), e.pool, db.ConcertSnapshot{
			UserID: user, LocationKey: jobs.LocationKey(s.loc), DedupKeys: []string{}, ComputedAt: s.at,
			Complete: true, ArtistRefs: []byte(`{}`), GenreHorizon: s.horizon,
		}); err != nil {
			t.Fatal(err)
		}
	}
	resp, rec := e.feed(tok, "?cities=all")
	if rec.Code != 200 || resp.ComputedAt == nil || !resp.ComputedAt.Equal(older) || resp.GenreHorizon != "2027-02-01" {
		t.Errorf("top level computed_at=%v horizon=%q: %s", resp.ComputedAt, resp.GenreHorizon, rec.Body.String())
	}
	// Without parameters, home's own values, as before.
	resp, _ = e.feed(tok, "")
	if resp.ComputedAt == nil || !resp.ComputedAt.Equal(newer) || resp.GenreHorizon != "2027-03-01" {
		t.Errorf("parameterless computed_at=%v horizon=%q", resp.ComputedAt, resp.GenreHorizon)
	}
}

// One city rewritten with a computed_at below another's newest still reaches
// "cities=all" through the cache.
func TestFeedCitiesCacheSeesRewriteBelowNewest(t *testing.T) {
	e := newFeedCitiesEnv(t)
	cached := e.withCache()
	user, tok := e.account("")
	e.addCity(user, cityPlace, "Baltimore")
	e.snapshot(user, homePlace, "u1:", snapOpts{age: 5 * time.Minute}, e.show("HomeOld", 10, "rock"))
	e.snapshot(user, cityPlace, "u1:", snapOpts{age: time.Minute}, e.show("BShow", 11, "rock"))
	if got := artistsOf(t, cached(tok, "?cities=all")); got != "BShow=u1:BShow,HomeOld=u1:HomeOld" {
		t.Fatalf("first read: %s", got)
	}
	e.snapshot(user, homePlace, "u1:", snapOpts{age: 3 * time.Minute}, e.show("HomeNew", 12, "rock"))
	if got := artistsOf(t, cached(tok, "?cities=all")); got != "BShow=u1:BShow,HomeNew=u1:HomeNew" {
		t.Errorf("after rewrite: %s", got)
	}
}

// Without the full user in the context the selection is home alone, never a
// read of the account's cities.
func TestSelectCitiesWithoutFullUserIsHomeOnly(t *testing.T) {
	h := &ConcertsHandler{}
	for _, q := range []string{"?cities=all", "?city=home"} {
		r := httptest.NewRequest("GET", "/me/concerts"+q, nil)
		sel, _, code := h.selectCities(r, auth.CurrentUser{}, homePlace)
		if code != 0 || len(sel) != 1 || sel[0].ID != "home" {
			t.Errorf("%s: %v %d", q, sel, code)
		}
	}
	r := httptest.NewRequest("GET", "/me/concerts?city=5b1f4e0a-8c1d-4f7e-9a53-0d2f6e7b1c41", nil)
	if _, _, code := h.selectCities(r, auth.CurrentUser{}, homePlace); code != 404 {
		t.Errorf("city id without full user: %d", code)
	}
}

// snapshotAt files a snapshot at an exact computed_at, so two cities can hold
// the same time.
func (e *feedCitiesEnv) snapshotAt(user uuid.UUID, loc concerts.Location, at time.Time, cs ...concerts.Concert) {
	e.t.Helper()
	refs := concerts.ArtistRefs{}
	keys := []string{}
	for _, c := range cs {
		keys = append(keys, c.DedupKey)
		refs[c.DedupKey] = concerts.ArtistRef{ID: "u1:" + c.Artist.Name, Name: c.Artist.Name, Genres: c.Artist.Genres}
	}
	raw, _ := json.Marshal(refs)
	if err := db.UpsertConcertSnapshot(context.Background(), e.pool, db.ConcertSnapshot{
		UserID: user, LocationKey: jobs.LocationKey(loc), DedupKeys: keys, ComputedAt: at, Complete: true, ArtistRefs: raw,
	}); err != nil {
		e.t.Fatal(err)
	}
}

// Fix round 1, item 1, the "at" half and the other direction: a city rewritten
// to exactly another city's computed_at reaches "all", whichever city it is;
// a single-city read and the parameterless feed never answer with the union,
// nor with each other, at any point; and a show generation bump (a status
// change) reaches "all" too.
func TestFeedCitiesCacheKeyFollowsEveryCity(t *testing.T) {
	e := newFeedCitiesEnv(t)
	cached := e.withCache()
	user, tok := e.account("")
	b := e.addCity(user, cityPlace, "Baltimore")
	bq := "?city=" + b.ID.String()
	t0 := time.Now().Add(-20 * time.Minute).UTC().Truncate(time.Microsecond)
	t1 := t0.Add(10 * time.Minute)
	h1, b1 := e.show("H1", 10, "rock"), e.show("B1", 11, "rock")
	e.snapshotAt(user, homePlace, t0, h1)
	e.snapshotAt(user, cityPlace, t1, b1)

	check := func(step, home, city, all string) {
		t.Helper()
		for _, c := range []struct{ q, want string }{{"", home}, {"?city=home", home}, {bq, city}, {"?cities=all", all}} {
			for i := 0; i < 2; i++ { // a miss, then a hit
				if got := artistsOf(t, cached(tok, c.q)); got != c.want {
					t.Errorf("%s %q read %d: got %s, want %s", step, c.q, i, got, c.want)
				}
			}
		}
	}
	check("start", "H1=u1:H1", "B1=u1:B1", "B1=u1:B1,H1=u1:H1")

	// Home rewritten to exactly B's time (the newest): the newest is unchanged.
	h2 := e.show("H2", 12, "rock")
	e.snapshotAt(user, homePlace, t1, h2)
	check("home at B's time", "H2=u1:H2", "B1=u1:B1", "B1=u1:B1,H2=u1:H2")

	// B, the non-home city, rewritten to a time below what it was and equal
	// to home's: newest falls, which the old key could also not see.
	b2 := e.show("B2", 13, "rock")
	e.snapshotAt(user, cityPlace, t0.Add(5*time.Minute), b2)
	check("B below", "H2=u1:H2", "B2=u1:B2", "B2=u1:B2,H2=u1:H2")

	// A changed status with the generation bumped reaches every selection.
	if _, err := e.pool.Exec(context.Background(),
		`UPDATE concerts SET data = jsonb_set(data, '{status}', '"postponed"') WHERE dedup_key = ANY($1)`,
		[]string{h2.DedupKey, b2.DedupKey}); err != nil {
		t.Fatal(err)
	}
	db.BumpShowGeneration()
	for _, q := range []string{"", bq, "?cities=all"} {
		resp, rec := e.cachedFeed(cached, tok, q)
		if rec.Code != 200 || len(resp.Events) == 0 {
			t.Fatalf("%q: %d %s", q, rec.Code, rec.Body.String())
		}
		for _, ev := range resp.Events {
			if ev.Status != "postponed" {
				t.Errorf("%q after a generation bump: %s status %q, want postponed", q, ev.Acts[0].Artist.Name, ev.Status)
			}
		}
	}
}

func (e *feedCitiesEnv) cachedFeed(cached func(tok, query string) *httptest.ResponseRecorder, tok, q string) (concertsResponse, *httptest.ResponseRecorder) {
	rec := cached(tok, q)
	var resp concertsResponse
	if rec.Code == 200 {
		resp = decode[concertsResponse](e.t, rec)
	}
	return resp, rec
}

// Fix round 1, item 4: a geocoder name with a control character is a 502 and
// stores nothing.
func TestCityGeocodedControlNameStoresNothing(t *testing.T) {
	e := newCitiesEnv(t)
	id, tok := e.user("", false)
	if rec := e.do(tok, "POST", "/me/cities", `{"query":"chicago nul","radius_miles":25}`); rec.Code != 502 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	cs, err := db.ListUserCities(context.Background(), e.pool, id)
	if err != nil || len(cs) != 0 {
		t.Errorf("cities after a refused geocode: %v %v", cs, err)
	}
}
