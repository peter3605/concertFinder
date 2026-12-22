package http

import (
	"context"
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

// CF-B42d: the length and empty checks read the decoded artist ID, not the
// escaped spelling, on both routes.
func TestSubscribedArtistChecksUseTheDecodedID(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	userID, token := newPicksUser(t, pool, loc)
	subs := &SubscribedArtistsHandler{Pool: pool}
	r := chi.NewRouter()
	r.Route("/api/me", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		r.Post("/subscribed-artists/{artistID}", subs.Post)
		r.Delete("/subscribed-artists/{artistID}", subs.Delete)
	})
	srv := httptest.NewServer(r)
	defer srv.Close()

	fits := strings.Repeat("a", maxArtistIDLen-3) // "tm:" + this is exactly the limit
	for _, c := range []struct {
		name, segment string
		want          int
		stored        string
	}{
		{"at the limit once decoded", "tm%3A" + fits, http.StatusNoContent, "tm:" + fits},
		{"one over once decoded", "tm%3A" + fits + "a", http.StatusBadRequest, ""},
		{"only a space", "%20", http.StatusBadRequest, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			// POST, look, then DELETE, which must also leave nothing behind.
			for _, method := range []string{http.MethodPost, http.MethodDelete} {
				req, err := http.NewRequest(method, srv.URL+"/api/me/subscribed-artists/"+c.segment, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+token)
				res, err := srv.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode != c.want {
					t.Errorf("%s = %d, want %d", method, res.StatusCode, c.want)
				}
				rows, err := db.ListSubscribedArtists(context.Background(), pool, userID)
				if err != nil {
					t.Fatal(err)
				}
				got := ""
				for _, a := range rows {
					got += a.SpotifyArtistID
				}
				want := c.stored
				if method == http.MethodDelete {
					want = ""
				}
				if got != want {
					t.Errorf("after %s: stored %q, want %q", method, got, want)
				}
			}
		})
	}
}
