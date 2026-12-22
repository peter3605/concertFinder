package http

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/picks"
	"github.com/peterho/concertfinder/internal/testdb"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// CF-B42 routes: the bell for every pick at once, which picks carry one, and
// removing a pick together with its bell.

func TestPickAlertRoutes(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	userID, token := newPicksUser(t, pool, loc)
	otherID, _ := newPicksUser(t, pool, loc)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/discovery/v2/attractions/K8vMJL.json" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"id":"K8vMJL","name":"MJ Lenderman","classifications":[{"primary":true,"segment":{"name":"Music"},"genre":{"name":"Rock"}}],"upcomingEvents":{"_total":4}}`)
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	h := &ArtistPicksHandler{Pool: pool, Picks: &picks.Service{TM: ticketmaster.NewClient(&http.Client{Transport: hostRewrite{base: base}}, "test-key")}}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		r.Get("/picks", h.List)
		r.Post("/picks", h.Add)
		r.Post("/picks/alerts", h.SetAlerts)
		r.Delete("/picks/{attractionID}", h.Delete)
	})
	do := func(method, path, body, tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	alertsOf := func(rec *httptest.ResponseRecorder) (int, bool) {
		var out struct {
			Alerts *bool `json:"alerts"`
		}
		var n struct {
			Alerts int `json:"alerts"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		_ = json.Unmarshal(rec.Body.Bytes(), &n)
		return n.Alerts, out.Alerts != nil && *out.Alerts
	}
	for _, id := range []string{"P1", "P2"} {
		if ok, err := db.AddArtistPick(ctx, pool, userID, db.ArtistPick{AttractionID: id, Name: id}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	if ok, err := db.AddArtistPick(ctx, pool, otherID, db.ArtistPick{AttractionID: "P1", Name: "P1"}); err != nil || !ok {
		t.Fatal(ok, err)
	}

	// Sessions and bodies.
	if rec := do("POST", "/me/picks/alerts", `{"enabled":true}`, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no session: %d", rec.Code)
	}
	for _, body := range []string{`{}`, `not json`, `{"enabled":"yes"}`} {
		if rec := do("POST", "/me/picks/alerts", body, token); rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: %d, want 400", body, rec.Code)
		}
	}

	// On, for this person only.
	rec := do("POST", "/me/picks/alerts", `{"enabled":true}`, token)
	if n, _ := alertsOf(rec); rec.Code != 200 || n != 2 {
		t.Fatalf("on: %d %s", rec.Code, rec.Body.String())
	}
	other, _ := db.ListArtistPicks(ctx, pool, otherID)
	if len(other) != 1 || other[0].Alerts {
		t.Errorf("another person's pick changed: %+v", other)
	}
	var list struct {
		Picks []db.ArtistPick `json:"picks"`
	}
	_ = json.Unmarshal(do("GET", "/me/picks", "", token).Body.Bytes(), &list)
	if len(list.Picks) != 2 || !list.Picks[0].Alerts || !list.Picks[1].Alerts {
		t.Errorf("GET /picks = %+v, want both with alerts", list.Picks)
	}

	// POST /picks carries alerts too, and picking again keeps the bell.
	rec = do("POST", "/me/picks", `{"attraction_id":"K8vMJL"}`, token)
	if _, has := alertsOf(rec); rec.Code != http.StatusCreated || has || !strings.Contains(rec.Body.String(), `"alerts":false`) {
		t.Errorf("new pick: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("POST", "/me/picks/alerts", `{"enabled":true}`, token); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	rec = do("POST", "/me/picks", `{"attraction_id":"K8vMJL"}`, token)
	if _, has := alertsOf(rec); !has {
		t.Errorf("picking again lost the bell: %s", rec.Body.String())
	}

	// Without the parameter the bell stays; with it both go.
	if rec := do("DELETE", "/me/picks/P1", "", token); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	if has, _ := db.PickHasAlert(ctx, pool, userID, "P1"); !has {
		t.Error("DELETE without ?alerts=off removed the bell")
	}
	if rec := do("DELETE", "/me/picks/P2?alerts=off", "", token); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	if has, _ := db.PickHasAlert(ctx, pool, userID, "P2"); has {
		t.Error("DELETE ?alerts=off left the bell")
	}
	if ps, _ := db.ListArtistPicks(ctx, pool, userID); len(ps) != 1 {
		t.Errorf("picks left = %+v", ps)
	}

	// Off.
	rec = do("POST", "/me/picks/alerts", `{"enabled":false}`, token)
	if n, _ := alertsOf(rec); rec.Code != 200 || n != 0 {
		t.Errorf("off: %d %s", rec.Code, rec.Body.String())
	}
	if has, _ := db.PickHasAlert(ctx, pool, otherID, "P1"); has {
		t.Error("never on for the other person") // sanity
	}
}

// Past the subscription cap the bulk call answers 409 and changes nothing.
func TestPickAlertsCapAnswers409AndChangesNothing(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	userID, token := newPicksUser(t, pool, concerts.Location{Latitude: 38.9, Longitude: -77, RadiusMiles: 50})
	if _, err := pool.Exec(ctx, `INSERT INTO user_subscribed_artists (user_id, spotify_artist_id)
SELECT $1, 'x' || g FROM generate_series(1, $2) g`, userID, maxSubscribedArtists-1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"P1", "P2"} {
		if _, err := db.AddArtistPick(ctx, pool, userID, db.ArtistPick{AttractionID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	h := &ArtistPicksHandler{Pool: pool}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		r.Post("/picks/alerts", h.SetAlerts)
	})
	req := httptest.NewRequest("POST", "/me/picks/alerts", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM user_subscribed_artists WHERE user_id = $1`, userID).Scan(&n)
	if n != maxSubscribedArtists-1 {
		t.Errorf("subscriptions = %d, want %d unchanged", n, maxSubscribedArtists-1)
	}
}
