package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
)

// The feed and refresh over more than one city (CF-B47b, docs/specs/cities.md).

var (
	homePlace = concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 40}
	cityPlace = concerts.Location{Latitude: 39.2904, Longitude: -76.6122, RadiusMiles: 40}
	thirdPlce = concerts.Location{Latitude: 40.4406, Longitude: -79.9959, RadiusMiles: 40}
)

type feedCitiesEnv struct {
	*citiesEnv
}

func newFeedCitiesEnv(t *testing.T) *feedCitiesEnv {
	e := newCitiesEnv(t)
	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(e.pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	h := &ConcertsHandler{Pool: e.pool, River: rc, FallbackLocation: homePlace, SnapshotStaleAfter: time.Hour}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(e.pool))
		r.Get("/concerts", h.Get)
		r.Post("/concerts/refresh", h.Refresh)
	})
	e.r = r
	return &feedCitiesEnv{e}
}

// account makes an account with home set. spotify "" is a picks account with
// one artist pick, which is what makes it a subject worth scanning.
func (e *feedCitiesEnv) account(spotify string) (uuid.UUID, string) {
	id, tok := e.user(spotify, spotify != "")
	ctx := context.Background()
	if err := db.UpsertUserLocation(ctx, e.pool, db.UserLocation{
		UserID: id, Latitude: homePlace.Latitude, Longitude: homePlace.Longitude, RadiusMiles: homePlace.RadiusMiles,
	}); err != nil {
		e.t.Fatal(err)
	}
	if spotify == "" {
		if _, err := db.AddArtistPick(ctx, e.pool, id, db.ArtistPick{AttractionID: "K1", Name: "Pick"}); err != nil {
			e.t.Fatal(err)
		}
	}
	return id, tok
}

func (e *feedCitiesEnv) addCity(id uuid.UUID, loc concerts.Location, label string) db.UserCity {
	e.t.Helper()
	c, err := db.AddUserCity(context.Background(), e.pool, db.UserCity{
		UserID: id, Latitude: loc.Latitude, Longitude: loc.Longitude, RadiusMiles: loc.RadiusMiles, Label: label,
	}, jobs.LocationKey(loc), 100)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

// show stores a show at "<artist>" and returns its dedup key.
func (e *feedCitiesEnv) show(artist string, days int, genre string) concerts.Concert {
	e.t.Helper()
	start := time.Now().UTC().AddDate(0, 0, days).Truncate(time.Hour)
	c := concerts.Concert{
		Artist: concerts.ArtistRef{Name: artist}, Date: start, LocalDate: start.Format("2006-01-02"),
		Venue: "Hall " + artist, City: "Town", State: "MD", Country: "US",
		Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/" + artist}},
	}
	c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	store(e.t, e.pool, c)
	c.Artist.Genres = []string{genre}
	return c
}

type snapOpts struct {
	incomplete bool
	retry      *time.Time
	age        time.Duration
}

// snapshot files shows under a place for the user, with this user's own refs
// (artist ID prefix idPrefix).
func (e *feedCitiesEnv) snapshot(user uuid.UUID, loc concerts.Location, idPrefix string, o snapOpts, cs ...concerts.Concert) {
	e.t.Helper()
	refs := concerts.ArtistRefs{}
	keys := []string{}
	for _, c := range cs {
		keys = append(keys, c.DedupKey)
		refs[c.DedupKey] = concerts.ArtistRef{ID: idPrefix + c.Artist.Name, Name: c.Artist.Name, Genres: c.Artist.Genres}
	}
	raw, _ := json.Marshal(refs)
	if err := db.UpsertConcertSnapshot(context.Background(), e.pool, db.ConcertSnapshot{
		UserID: user, LocationKey: jobs.LocationKey(loc), DedupKeys: keys,
		ComputedAt: time.Now().Add(-o.age), Complete: !o.incomplete, RetryAfter: o.retry, ArtistRefs: raw,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *feedCitiesEnv) scanJobs(user uuid.UUID) map[string]int {
	e.t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT args->>'latitude' FROM river_job WHERE args->>'user_id' = $1`, user.String())
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var lat string
		if err := rows.Scan(&lat); err != nil {
			e.t.Fatal(err)
		}
		out[lat]++
	}
	return out
}

func (e *feedCitiesEnv) feed(tok, query string) (concertsResponse, *httptest.ResponseRecorder) {
	e.t.Helper()
	rec := e.do(tok, "GET", "/me/concerts"+query, "")
	var resp concertsResponse
	if rec.Code == 200 {
		resp = decode[concertsResponse](e.t, rec)
	}
	return resp, rec
}

func ids(es []concerts.Event) map[string][]string {
	out := map[string][]string{}
	for _, e := range es {
		out[e.Acts[0].Artist.Name] = e.CityIDs
	}
	return out
}

func TestFeedWithoutCityParametersIsHomeOnlyAndHasNoCityFields(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("")
	city := e.addCity(user, cityPlace, "Baltimore")
	a, b := e.show("Alpha", 10, "rock"), e.show("Bravo", 11, "rock")
	e.snapshot(user, homePlace, "tm:", snapOpts{}, a)
	e.snapshot(user, cityPlace, "tm:", snapOpts{}, b)
	_ = city

	resp, rec := e.feed(tok, "")
	if resp.Count != 1 || resp.Events[0].Acts[0].Artist.Name != "Alpha" {
		t.Fatalf("home only expected: %s", rec.Body.String())
	}
	for _, key := range []string{`"cities"`, `"city_ids"`} {
		if strings.Contains(rec.Body.String(), key) {
			t.Errorf("response without parameters carries %s: %s", key, rec.Body.String())
		}
	}
	// An unrecognised value is no parameter at all.
	if _, rec := e.feed(tok, "?cities=none"); strings.Contains(rec.Body.String(), `"cities"`) {
		t.Errorf("cities=none changed the response")
	}
}

func TestFeedAllCitiesUnionDedupsAndTagsCities(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("")
	b := e.addCity(user, cityPlace, "Baltimore")
	c := e.addCity(user, thirdPlce, "Pittsburgh")
	shared := e.show("Shared", 10, "rock")
	homeOnly := e.show("HomeOnly", 12, "jazz")
	bOnly := e.show("BOnly", 11, "rock")
	// Home and B both found Shared; each snapshot holds this viewer's own ref
	// for it. The first (home's) is the one the union keeps.
	e.snapshot(user, homePlace, "home:", snapOpts{}, shared, homeOnly)
	e.snapshot(user, cityPlace, "b:", snapOpts{}, shared, bOnly)
	// The third city has no snapshot yet.

	resp, rec := e.feed(tok, "?cities=all")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if resp.Count != 3 || len(resp.Events) != 3 {
		t.Fatalf("want 3 events (a show in two cities once), got %d: %s", resp.Count, rec.Body.String())
	}
	got := ids(resp.Events)
	if want := []string{"home", b.ID.String()}; strings.Join(got["Shared"], ",") != strings.Join(want, ",") {
		t.Errorf("Shared city_ids = %v, want %v", got["Shared"], want)
	}
	if strings.Join(got["HomeOnly"], ",") != "home" || strings.Join(got["BOnly"], ",") != b.ID.String() {
		t.Errorf("city_ids = %v", got)
	}
	// Date order across the union.
	if resp.Events[0].Acts[0].Artist.Name != "Shared" || resp.Events[1].Acts[0].Artist.Name != "BOnly" || resp.Events[2].Acts[0].Artist.Name != "HomeOnly" {
		t.Errorf("not in date order: %s", rec.Body.String())
	}
	// This viewer's ref for the shared show comes from the home snapshot.
	if id := resp.Events[0].Acts[0].Artist.ID; id != "home:Shared" {
		t.Errorf("Shared carries %q, want the home snapshot's", id)
	}
	// Facets count what a click returns: rock is Shared and BOnly.
	for _, f := range resp.Facets.Genres {
		if f.Value != "rock" {
			continue
		}
		clicked, _ := e.feed(tok, "?cities=all&genre=rock")
		if f.Count != clicked.Count || f.Count != 2 {
			t.Errorf("rock facet %d, a click returns %d, want 2", f.Count, clicked.Count)
		}
	}
	// Per-city shape: ids, location, and the one without a snapshot is
	// refreshing, not incomplete.
	if len(resp.Cities) != 3 || resp.Cities[0].ID != "home" || resp.Cities[1].ID != b.ID.String() || resp.Cities[2].ID != c.ID.String() {
		t.Fatalf("cities = %+v", resp.Cities)
	}
	if resp.Cities[1].Label != "Baltimore" || resp.Cities[1].Location.RadiusMiles != cityPlace.RadiusMiles {
		t.Errorf("city entry = %+v", resp.Cities[1])
	}
	if resp.Cities[0].Refreshing || resp.Cities[1].Refreshing || !resp.Cities[2].Refreshing || resp.Cities[2].ComputedAt != nil {
		t.Errorf("refreshing flags = %+v", resp.Cities)
	}
	if !resp.Refreshing || !resp.Complete || resp.Location != homePlace {
		t.Errorf("top level refreshing=%v complete=%v location=%+v", resp.Refreshing, resp.Complete, resp.Location)
	}
	// Only the city that needed a scan got one.
	if jobsFor := e.scanJobs(user); len(jobsFor) != 1 || jobsFor["40.4406"] != 1 {
		t.Errorf("enqueued scans = %v, want one at the third city", jobsFor)
	}
	// Facets are built before the user's filters, so they do not move.
	if len(resp.Facets.Genres) != 2 {
		t.Errorf("genre facets = %+v", resp.Facets.Genres)
	}
}

func TestFeedCitiesJudgeStaleAndRetryAfterPerCity(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("")
	b := e.addCity(user, cityPlace, "Baltimore")
	c := e.addCity(user, thirdPlce, "Pittsburgh")
	soon, late := time.Now().Add(2*time.Hour).UTC().Truncate(time.Second), time.Now().Add(5*time.Hour).UTC().Truncate(time.Second)
	// Home is old (stale, enqueued); B is quota-capped until soon; C until late.
	e.snapshot(user, homePlace, "h:", snapOpts{age: 3 * time.Hour})
	e.snapshot(user, cityPlace, "b:", snapOpts{incomplete: true, retry: &soon})
	e.snapshot(user, thirdPlce, "c:", snapOpts{incomplete: true, retry: &late})

	resp, rec := e.feed(tok, "?cities=all")
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if resp.Complete {
		t.Error("complete must be false when any city is incomplete")
	}
	if resp.RetryAfter == nil || !resp.RetryAfter.Equal(late) {
		t.Errorf("retry_after = %v, want the latest, %v", resp.RetryAfter, late)
	}
	byID := map[string]feedCityDTO{}
	for _, c := range resp.Cities {
		byID[c.ID] = c
	}
	if byID[b.ID.String()].RetryAfter == nil || !byID[b.ID.String()].RetryAfter.Equal(soon) || byID[b.ID.String()].Complete {
		t.Errorf("B entry = %+v", byID[b.ID.String()])
	}
	// An old complete snapshot is the only one that scans; a city waiting on
	// its quota does not.
	if jobsFor := e.scanJobs(user); len(jobsFor) != 1 || jobsFor["38.9172"] != 1 {
		t.Errorf("enqueued scans = %v, want home only", jobsFor)
	}
	if !resp.Refreshing || !byID["home"].Refreshing || byID[c.ID.String()].Refreshing {
		t.Errorf("refreshing: top=%v %+v", resp.Refreshing, resp.Cities)
	}
}

func TestSpotifyAccountGetsHomeOnlyForAllCities(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("sp-")
	// A city row it could not have made through the API, to prove the rule
	// rather than the absence of data.
	e.addCity(user, cityPlace, "Baltimore")
	e.snapshot(user, homePlace, "tm:", snapOpts{}, e.show("Alpha", 10, "rock"))

	resp, rec := e.feed(tok, "?cities=all")
	if rec.Code != 200 || len(resp.Cities) != 1 || resp.Cities[0].ID != "home" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := e.do(tok, "GET", "/me/concerts?city="+uuid.NewString(), ""); rec.Code != 404 {
		t.Errorf("unknown city: %d", rec.Code)
	}
}

func TestFeedSingleCityHomeCityAndNotFound(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("")
	b := e.addCity(user, cityPlace, "Baltimore")
	other, otherTok := e.account("")
	theirs := e.addCity(other, thirdPlce, "Theirs")
	_ = otherTok
	home, bOnly := e.show("HomeShow", 10, "rock"), e.show("BShow", 11, "rock")
	e.snapshot(user, homePlace, "h:", snapOpts{}, home)
	e.snapshot(user, cityPlace, "b:", snapOpts{}, bOnly)

	resp, rec := e.feed(tok, "?city=home")
	if rec.Code != 200 || resp.Count != 1 || len(resp.Cities) != 1 || resp.Cities[0].ID != "home" || strings.Join(resp.Events[0].CityIDs, ",") != "home" {
		t.Fatalf("city=home: %d %s", rec.Code, rec.Body.String())
	}
	resp, rec = e.feed(tok, "?city="+b.ID.String())
	if rec.Code != 200 || resp.Count != 1 || resp.Events[0].Acts[0].Artist.Name != "BShow" || resp.Cities[0].ID != b.ID.String() {
		t.Fatalf("city=<id>: %d %s", rec.Code, rec.Body.String())
	}
	// The location stays home's, for a client that reads it.
	if resp.Location != homePlace {
		t.Errorf("location = %+v, want home's", resp.Location)
	}
	for _, q := range []string{"?city=" + theirs.ID.String(), "?city=" + uuid.NewString(), "?city=not-an-id"} {
		if rec := e.do(tok, "GET", "/me/concerts"+q, ""); rec.Code != 404 {
			t.Errorf("%s: %d, want 404", q, rec.Code)
		}
		if rec := e.do(tok, "POST", "/me/concerts/refresh"+q, ""); rec.Code != 404 {
			t.Errorf("refresh %s: %d, want 404", q, rec.Code)
		}
	}
}

// The overlay is per viewer: two accounts whose snapshots hold the same show
// each see their own ID for it across a union, and never the other's.
func TestUnionKeepsEachViewersOwnArtistRefs(t *testing.T) {
	e := newFeedCitiesEnv(t)
	u1, t1 := e.account("")
	u2, t2 := e.account("")
	e.addCity(u1, cityPlace, "B")
	e.addCity(u2, cityPlace, "B")
	s := e.show("Shared", 10, "rock")
	e.snapshot(u1, homePlace, "one:", snapOpts{}, s)
	e.snapshot(u1, cityPlace, "one-b:", snapOpts{}, s)
	e.snapshot(u2, homePlace, "two:", snapOpts{}, s)
	e.snapshot(u2, cityPlace, "two-b:", snapOpts{}, s)
	for _, tc := range []struct{ tok, want string }{{t1, "one:Shared"}, {t2, "two:Shared"}, {t1, "one:Shared"}} {
		resp, rec := e.feed(tc.tok, "?cities=all")
		if rec.Code != 200 || resp.Count != 1 || resp.Events[0].Acts[0].Artist.ID != tc.want {
			t.Errorf("want %s: %d %s", tc.want, rec.Code, rec.Body.String())
		}
	}
}

func TestRefreshAcrossCities(t *testing.T) {
	e := newFeedCitiesEnv(t)
	user, tok := e.account("")
	b := e.addCity(user, cityPlace, "Baltimore")
	e.addCity(user, thirdPlce, "Pittsburgh")

	// Home just scanned (too_soon); B has no snapshot (allowed): 202.
	e.snapshot(user, homePlace, "h:", snapOpts{age: time.Minute})
	rec := e.do(tok, "POST", "/me/concerts/refresh?cities=all", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("any city enqueued: %d %s", rec.Code, rec.Body.String())
	}
	if jobsFor := e.scanJobs(user); jobsFor["39.2904"] != 1 || jobsFor["40.4406"] != 1 || jobsFor["38.9172"] != 0 {
		t.Errorf("enqueued = %v, want the two cities without a recent scan", jobsFor)
	}
	// Without parameters it is home alone, which is refused.
	if rec := e.do(tok, "POST", "/me/concerts/refresh", ""); rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "too_soon") {
		t.Errorf("home only: %d %s", rec.Code, rec.Body.String())
	}

	// None enqueued: every city refused. The soonest lift wins, with its reason.
	e2 := newFeedCitiesEnv(t)
	user2, tok2 := e2.account("")
	e2.addCity(user2, cityPlace, "Baltimore")
	quota := time.Now().Add(4 * time.Hour).UTC().Truncate(time.Second)
	e2.snapshot(user2, homePlace, "h:", snapOpts{age: time.Minute})
	e2.snapshot(user2, cityPlace, "b:", snapOpts{incomplete: true, retry: &quota})
	rec = e2.do(tok2, "POST", "/me/concerts/refresh?cities=all", "")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("all refused: %d %s", rec.Code, rec.Body.String())
	}
	got := decode[refreshResponse](t, rec)
	want := time.Now().Add(-time.Minute + ManualRefreshMinInterval)
	if got.Reason != "too_soon" || got.RetryAfter == nil || got.RetryAfter.Sub(want).Abs() > time.Minute || got.Refreshing {
		t.Errorf("refusal = %+v, want too_soon at ~%v", got, want)
	}
	// city=<id> alone speaks for that city.
	cid := e2.cityID(user2)
	rec = e2.do(tok2, "POST", "/me/concerts/refresh?city="+cid, "")
	if got := decode[refreshResponse](t, rec); rec.Code != 429 || got.Reason != "quota_exhausted" || !got.RetryAfter.Equal(quota) {
		t.Errorf("city refusal: %d %+v", rec.Code, got)
	}
	_ = b
}

func (e *feedCitiesEnv) cityID(user uuid.UUID) string {
	cs, err := db.ListUserCities(context.Background(), e.pool, user)
	if err != nil || len(cs) == 0 {
		e.t.Fatal(err)
	}
	return cs[0].ID.String()
}
