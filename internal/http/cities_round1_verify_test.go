package http

import (
	"context"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
)

// CF-B47a fix round 1 verification: the visit moved into AddUserCity's
// transaction. These pin the neighbours of that change.

func visitKeys(t *testing.T, e *citiesEnv, id any) []string {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT location_key FROM user_location_visits WHERE user_id = $1 ORDER BY location_key`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		out = append(out, k)
	}
	return out
}

func assertRetryAfterIsTheNextUTCDay(t *testing.T, rec *httptest.ResponseRecorder, what string) {
	t.Helper()
	if rec.Code != 429 {
		t.Fatalf("%s: %d %s, want 429", what, rec.Code, rec.Body.String())
	}
	s, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || s < 1 || s > 86400 {
		t.Errorf("%s: Retry-After %q, want whole seconds in 1..86400", what, rec.Header().Get("Retry-After"))
	}
	if !strings.Contains(rec.Body.String(), "too many different locations today") {
		t.Errorf("%s: body %q, want PUT /location's 429 text", what, rec.Body.String())
	}
}

// PUT /me/location still records its visit under the scan's key, a revisit is
// free, and home and cities draw on one daily allowance. At the cap both
// answer the same 429, a city add refused there inserts nothing, and a city at
// a place already opened today is still allowed.
func TestHomeAndCitiesShareOneDailyLocationAllowance(t *testing.T) {
	e := newCitiesEnv(t)
	ctx := context.Background()
	loc := &LocationHandler{Pool: e.pool, Geocoder: nil}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(e.pool))
		r.Put("/location", loc.Put)
		r.Post("/cities", (&CitiesHandler{Pool: e.pool}).Post)
	})
	e.r = r
	id, tok := e.user("", false)
	keyA := jobs.LocationKey(concerts.Location{Latitude: 10, Longitude: 20, RadiusMiles: 25})

	for i := 0; i < 2; i++ {
		if rec := e.do(tok, "PUT", "/me/location", `{"latitude":10,"longitude":20,"radius_miles":25}`); rec.Code != 200 {
			t.Fatalf("PUT home %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	if got := visitKeys(t, e, id); len(got) != 1 || got[0] != keyA {
		t.Fatalf("visits after two PUTs of one place = %v, want [%s]", got, keyA)
	}
	// A city at home's own place is a revisit: 201, no new slot.
	if rec := e.do(tok, "POST", "/me/cities", `{"latitude":10,"longitude":20,"radius_miles":25}`); rec.Code != 201 {
		t.Fatalf("city at home's place: %d %s", rec.Code, rec.Body.String())
	}
	if got := visitKeys(t, e, id); len(got) != 1 {
		t.Fatalf("visits after a city at home's place = %v, want only home's", got)
	}
	// Fill the rest of the day's slots.
	for i := 1; i < maxDailyLocations; i++ {
		if ok, err := db.RecordLocationVisit(ctx, e.pool, id, "seed-"+strconv.Itoa(i), maxDailyLocations); err != nil || !ok {
			t.Fatalf("seed %d: %v %v", i, ok, err)
		}
	}
	assertRetryAfterIsTheNextUTCDay(t, e.do(tok, "PUT", "/me/location", `{"latitude":30,"longitude":40,"radius_miles":25}`), "PUT new home at cap")
	if l, _, _ := db.GetUserLocation(ctx, e.pool, id); l.Latitude != 10 || l.Longitude != 20 {
		t.Errorf("home moved to %v,%v on a refused PUT", l.Latitude, l.Longitude)
	}
	assertRetryAfterIsTheNextUTCDay(t, e.do(tok, "POST", "/me/cities", `{"latitude":30,"longitude":40,"radius_miles":25}`), "new city at cap")
	var cities int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM user_cities WHERE user_id = $1`, id).Scan(&cities)
	if cities != 1 {
		t.Errorf("%d cities after a 429, want 1", cities)
	}
	if got := visitKeys(t, e, id); len(got) != maxDailyLocations {
		t.Errorf("%d visits after the refusals, want %d", len(got), maxDailyLocations)
	}
	// At the cap, a city at a place already opened today is still a revisit.
	if rec := e.do(tok, "POST", "/me/cities", `{"latitude":10,"longitude":20,"radius_miles":25,"label":"Again"}`); rec.Code != 201 {
		t.Errorf("city at a place visited today, at the cap: %d %s, want 201", rec.Code, rec.Body.String())
	}
}

// The visit and the insert commit or roll back together: an insert that fails
// after the visit was claimed leaves no visit behind. A NUL byte is refused by
// Postgres's text type, so it fails exactly the INSERT.
func TestAddUserCityRollsBackItsVisitWhenTheInsertFails(t *testing.T) {
	e := newCitiesEnv(t)
	ctx := context.Background()
	id, tok := e.user("", false)

	_, err := db.AddUserCity(ctx, e.pool, db.UserCity{UserID: id, Latitude: 1, Longitude: 2, RadiusMiles: 25, Label: "bad\x00label"}, "k-direct", maxDailyLocations)
	if err == nil || errors.Is(err, db.ErrTooManyCities) || errors.Is(err, db.ErrLocationCap) {
		t.Fatalf("AddUserCity with a NUL label: err = %v, want the insert's error", err)
	}
	// Through the route as well.
	if rec := e.do(tok, "POST", "/me/cities", `{"latitude":3,"longitude":4,"radius_miles":25,"label":"bad\u0000label"}`); rec.Code < 400 {
		t.Fatalf("POST with a NUL label: %d", rec.Code)
	}
	if got := visitKeys(t, e, id); len(got) != 0 {
		t.Errorf("visits after failed inserts = %v, want none", got)
	}
	var cities int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM user_cities WHERE user_id = $1`, id).Scan(&cities)
	if cities != 0 {
		t.Errorf("%d cities after failed inserts", cities)
	}
	// And a commit: the next good add spends its visit and keeps its city.
	if _, err := db.AddUserCity(ctx, e.pool, db.UserCity{UserID: id, Latitude: 1, Longitude: 2, RadiusMiles: 25, Label: "ok"}, "k-direct", maxDailyLocations); err != nil {
		t.Fatal(err)
	}
	if got := visitKeys(t, e, id); len(got) != 1 || got[0] != "k-direct" {
		t.Errorf("visits after a good add = %v, want [k-direct]", got)
	}
}
