package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// The site's bell in Settings (CF-B42b) uses the subscribed-artists route with
// "tm:<attraction id>" in the path. The bell is only real if GET /picks then
// reports it, for this person and nobody else, and the same path turns it off.
func TestPickBellThroughSubscribedArtistsRoute(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	userID, token := newPicksUser(t, pool, loc)
	otherID, otherToken := newPicksUser(t, pool, loc)
	pick := db.ArtistPick{AttractionID: "K8vBell", Name: "MJ Lenderman"}
	if ok, err := db.AddArtistPick(ctx, pool, userID, pick); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := db.AddArtistPick(ctx, pool, otherID, pick); err != nil || !ok {
		t.Fatal(ok, err)
	}

	picksH := &ArtistPicksHandler{Pool: pool}
	subs := &SubscribedArtistsHandler{Pool: pool}
	r := chi.NewRouter()
	r.Route("/api/me", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		r.Get("/picks", picksH.List)
		r.Post("/subscribed-artists/{artistID}", subs.Post)
		r.Delete("/subscribed-artists/{artistID}", subs.Delete)
	})
	do := func(method, path, body, tok string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	bell := func(tok string) bool {
		t.Helper()
		var out struct {
			Picks []db.ArtistPick `json:"picks"`
		}
		rec := do(http.MethodGet, "/api/me/picks", "", tok)
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Picks) != 1 {
			t.Fatalf("GET /picks: %d %s (%v)", rec.Code, rec.Body.String(), err)
		}
		return out.Picks[0].Alerts
	}

	const path = "/api/me/subscribed-artists/tm:K8vBell"
	if bell(token) {
		t.Fatal("a new pick has its bell on")
	}
	if rec := do(http.MethodPost, path, `{"display_name":"MJ Lenderman"}`, token); rec.Code/100 != 2 {
		t.Fatalf("bell on: %d %s", rec.Code, rec.Body.String())
	}
	if !bell(token) {
		t.Error("bell on: GET /picks still says alerts are off")
	}
	if bell(otherToken) {
		t.Error("another person's bell turned on")
	}
	if rec := do(http.MethodDelete, path, "", token); rec.Code/100 != 2 {
		t.Fatalf("bell off: %d %s", rec.Code, rec.Body.String())
	}
	if bell(token) {
		t.Error("bell off: GET /picks still says alerts are on")
	}
}
