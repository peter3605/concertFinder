package http

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/geocoding"
	"github.com/peterho/concertfinder/internal/jobs"
	"github.com/peterho/concertfinder/internal/testdb"
)

// /me/cities (CF-B47a), driven through a real session and RequireUser. CSRF is
// not mounted: it is one line in main.go, shared with every other /me route.

type citiesEnv struct {
	t    *testing.T
	pool *pgxpool.Pool
	r    http.Handler
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newCitiesEnv(t *testing.T) *citiesEnv {
	pool := testdb.Isolated(t, "../../migrations")
	g := geocoding.NewClient("test")
	g.HTTP = &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		body := `[]`
		if strings.Contains(r.URL.Query().Get("q"), "chicago") {
			body = `[{"display_name":"Chicago, Cook County, Illinois, United States","lat":"41.8755616","lon":"-87.6244212"}]`
		}
		if strings.Contains(r.URL.Query().Get("q"), "nul") {
			body = `[{"display_name":"Chi\u0000cago","lat":"41.87","lon":"-87.62"}]`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	h := &CitiesHandler{Pool: pool, Geocoder: g}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		r.Get("/cities", h.List)
		r.Post("/cities", h.Post)
		r.Delete("/cities/{id}", h.Delete)
	})
	return &citiesEnv{t: t, pool: pool, r: r}
}

// user makes an account and a session; spotify names the identity ("" none)
// and connected whether it holds a credential.
func (e *citiesEnv) user(spotify string, connected bool) (uuid.UUID, string) {
	e.t.Helper()
	id := uuid.New()
	var sp any
	if spotify != "" {
		sp = spotify + id.String()
	}
	tok, nonce := []byte{}, []byte{}
	if connected {
		tok, nonce = []byte("x"), []byte("y")
	}
	if _, err := e.pool.Exec(context.Background(), `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce) VALUES ($1, $2, 'C', $3, $4)`,
		id, sp, tok, nonce); err != nil {
		e.t.Fatal(err)
	}
	token := uuid.NewString() + uuid.NewString()
	if err := db.CreateSession(context.Background(), e.pool, db.Session{
		ID: uuid.NewString(), TokenHash: auth.HashSessionToken(token), UserID: id, ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		e.t.Fatal(err)
	}
	return id, token
}

func (e *citiesEnv) do(token, method, path, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: token})
	rec := httptest.NewRecorder()
	e.r.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func TestCitiesAddListDeleteAndLabels(t *testing.T) {
	e := newCitiesEnv(t)
	_, tok := e.user("", false)

	rec := e.do(tok, "GET", "/me/cities", "")
	if got := decode[citiesResponse](t, rec); rec.Code != 200 || !got.Available || got.Max != 2 || len(got.Cities) != 0 {
		t.Fatalf("empty list: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("list is not no-store")
	}

	// A query: the geocoder's name, rounded coordinates.
	rec = e.do(tok, "POST", "/me/cities", `{"query":"chicago","radius_miles":40,"label":"ignored"}`)
	if rec.Code != 201 {
		t.Fatalf("add by query: %d %s", rec.Code, rec.Body.String())
	}
	c1 := decode[cityDTO](t, rec)
	if c1.Label != "Chicago, Cook County, Illinois, United States" || c1.Latitude != 41.88 || c1.Longitude != -87.62 || c1.RadiusMiles != 40 || c1.ID == "" {
		t.Errorf("city = %+v", c1)
	}
	// Coordinates with a typed label, trimmed.
	rec = e.do(tok, "POST", "/me/cities", `{"latitude":34.0522,"longitude":-118.2437,"radius_miles":25,"label":"  Los Angeles  "}`)
	if rec.Code != 201 {
		t.Fatalf("add by coordinates: %d %s", rec.Code, rec.Body.String())
	}
	if c2 := decode[cityDTO](t, rec); c2.Label != "Los Angeles" || c2.Latitude != 34.05 {
		t.Errorf("city = %+v", c2)
	}
	// Third: full, and no visit spent.
	rec = e.do(tok, "POST", "/me/cities", `{"latitude":47.6,"longitude":-122.3,"radius_miles":25}`)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"too_many_cities"`) {
		t.Errorf("third city: %d %s", rec.Code, rec.Body.String())
	}
	var visits int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM user_location_visits`).Scan(&visits)
	if visits != 2 {
		t.Errorf("%d visits recorded, want 2 (a refused add spends none)", visits)
	}

	got := decode[citiesResponse](t, e.do(tok, "GET", "/me/cities", ""))
	if len(got.Cities) != 2 || got.Cities[0].ID != c1.ID {
		t.Errorf("list = %+v, want oldest first", got)
	}
	if rec := e.do(tok, "DELETE", "/me/cities/"+c1.ID, ""); rec.Code != 204 {
		t.Errorf("delete: %d", rec.Code)
	}
	if got := decode[citiesResponse](t, e.do(tok, "GET", "/me/cities", "")); len(got.Cities) != 1 {
		t.Errorf("after delete: %+v", got)
	}
}

func TestCityLabelRulesAndValidation(t *testing.T) {
	e := newCitiesEnv(t)
	_, tok := e.user("", false)
	for _, tc := range []struct {
		name, body string
		code       int
	}{
		{"no place", `{"radius_miles":25}`, 400},
		{"no radius", `{"latitude":1,"longitude":1}`, 400},
		{"radius too big", `{"latitude":1,"longitude":1,"radius_miles":501}`, 400},
		{"bad coordinates", `{"latitude":91,"longitude":1,"radius_miles":25}`, 400},
		{"label too long", `{"latitude":1,"longitude":1,"radius_miles":25,"label":"` + strings.Repeat("x", 61) + `"}`, 400},
		{"unknown place", `{"query":"nowhere","radius_miles":25}`, 404},
		{"control character in a label", `{"latitude":1,"longitude":1,"radius_miles":25,"label":"a\u0000b"}`, 400},
		{"newline in a label", `{"latitude":1,"longitude":1,"radius_miles":25,"label":"a\nb"}`, 400},
		{"control character in a geocoded name", `{"query":"chicago nul","radius_miles":25}`, 502},
	} {
		if rec := e.do(tok, "POST", "/me/cities", tc.body); rec.Code != tc.code {
			t.Errorf("%s: %d %s, want %d", tc.name, rec.Code, rec.Body.String(), tc.code)
		}
	}
	// Unknown fields are ignored; no label falls back to the coordinates.
	rec := e.do(tok, "POST", "/me/cities", `{"latitude":10.123,"longitude":-20.456,"radius_miles":25,"surprise":true}`)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if c := decode[cityDTO](t, rec); c.Label != "10.12, -20.46" {
		t.Errorf("fallback label = %q", c.Label)
	}
	// Exactly 60 characters is allowed.
	rec = e.do(tok, "POST", "/me/cities", `{"latitude":11,"longitude":-21,"radius_miles":25,"label":"`+strings.Repeat("é", 60)+`"}`)
	if rec.Code != 201 {
		t.Errorf("60-character label: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCitiesAreRefusedForASpotifyAccountButStillListed(t *testing.T) {
	e := newCitiesEnv(t)
	for name, connected := range map[string]bool{"connected": true, "disconnected": false} {
		id, tok := e.user("sp-", connected)
		rec := e.do(tok, "POST", "/me/cities", `{"latitude":41,"longitude":-87,"radius_miles":25}`)
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"cities_not_available"`) {
			t.Errorf("%s: add: %d %s", name, rec.Code, rec.Body.String())
		}
		var n int
		_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM user_location_visits WHERE user_id = $1`, id).Scan(&n)
		if n != 0 {
			t.Errorf("%s: a refused add spent a visit", name)
		}
		// A row left from before is listed, and can be deleted.
		var cid string
		if err := e.pool.QueryRow(context.Background(), `INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label) VALUES ($1, 1, 1, 25, 'Old') RETURNING id::text`, id).Scan(&cid); err != nil {
			t.Fatal(err)
		}
		got := decode[citiesResponse](t, e.do(tok, "GET", "/me/cities", ""))
		if got.Available || len(got.Cities) != 1 {
			t.Errorf("%s: list = %+v, want unavailable with the row listed", name, got)
		}
		if rec := e.do(tok, "DELETE", "/me/cities/"+cid, ""); rec.Code != 204 {
			t.Errorf("%s: delete: %d", name, rec.Code)
		}
	}
}

func TestAddingACityAtTheDailyLocationCapIs429(t *testing.T) {
	e := newCitiesEnv(t)
	id, tok := e.user("", false)
	for i := 0; i < maxDailyLocations; i++ {
		if ok, err := db.RecordLocationVisit(context.Background(), e.pool, id, "other-"+string(rune('a'+i)), maxDailyLocations); err != nil || !ok {
			t.Fatalf("seed visit %d: %v %v", i, ok, err)
		}
	}
	rec := e.do(tok, "POST", "/me/cities", `{"latitude":41,"longitude":-87,"radius_miles":25}`)
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Errorf("%d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestAnotherUsersCityIs404AndSurvives(t *testing.T) {
	e := newCitiesEnv(t)
	owner, otok := e.user("", false)
	_, stranger := e.user("", false)
	var cid string
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label) VALUES ($1, 1, 1, 25, 'Mine') RETURNING id::text`, owner).Scan(&cid); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{cid, uuid.NewString(), "not-a-uuid"} {
		if rec := e.do(stranger, "DELETE", "/me/cities/"+id, ""); rec.Code != 404 {
			t.Errorf("delete %s: %d, want 404", id, rec.Code)
		}
	}
	if got := decode[citiesResponse](t, e.do(otok, "GET", "/me/cities", "")); len(got.Cities) != 1 {
		t.Error("the owner's city did not survive")
	}
	if got := decode[citiesResponse](t, e.do(stranger, "GET", "/me/cities", "")); len(got.Cities) != 0 {
		t.Error("a stranger's list shows another's city")
	}
}

func TestTwoConcurrentAddsForTheLastPlaceGiveOneCreatedAndOneConflict(t *testing.T) {
	e := newCitiesEnv(t)
	id, tok := e.user("", false)
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label) VALUES ($1, 1, 1, 25, 'First')`, id); err != nil {
		t.Fatal(err)
	}
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i, body := range []string{
		`{"latitude":41,"longitude":-87,"radius_miles":25}`,
		`{"latitude":34,"longitude":-118,"radius_miles":25}`,
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = e.do(tok, "POST", "/me/cities", body).Code
		}()
	}
	wg.Wait()
	if !(codes[0] == 201 && codes[1] == 409 || codes[0] == 409 && codes[1] == 201) {
		t.Errorf("codes = %v, want one 201 and one 409", codes)
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM user_cities WHERE user_id = $1`, id).Scan(&n)
	if n != 2 {
		t.Errorf("%d cities held, want 2", n)
	}
}

func TestDeletingACityDeletesItsSnapshotAndTheAccountDeletesItsCities(t *testing.T) {
	e := newCitiesEnv(t)
	ctx := context.Background()
	id, tok := e.user("", false)
	rec := e.do(tok, "POST", "/me/cities", `{"latitude":41.88,"longitude":-87.63,"radius_miles":40}`)
	c := decode[cityDTO](t, rec)
	other := e.do(tok, "POST", "/me/cities", `{"latitude":34.05,"longitude":-118.24,"radius_miles":40}`)
	if other.Code != 201 {
		t.Fatal(other.Body.String())
	}
	snap := func(lat, lng float64) {
		key := jobs.LocationKey(concerts.Location{Latitude: lat, Longitude: lng, RadiusMiles: 40})
		if err := db.UpsertConcertSnapshot(ctx, e.pool, db.ConcertSnapshot{UserID: id, LocationKey: key, DedupKeys: []string{}, ComputedAt: time.Now(), Complete: true}); err != nil {
			t.Fatal(err)
		}
	}
	snap(41.88, -87.63)
	snap(34.05, -118.24)
	if rec := e.do(tok, "DELETE", "/me/cities/"+c.ID, ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	var n int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM user_concert_snapshots WHERE user_id = $1`, id).Scan(&n)
	if n != 1 {
		t.Errorf("%d snapshots left, want only the other city's", n)
	}
	if err := db.DeleteUser(ctx, e.pool, id, nil); err != nil {
		t.Fatal(err)
	}
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM user_cities`).Scan(&n)
	if n != 0 {
		t.Errorf("%d cities survived the account", n)
	}
}
