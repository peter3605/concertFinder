package http

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// The site's card and /subscribe bells send encodeURIComponent("tm:X"), which
// is "tm%3AX" (CF-B42d). Both spellings must mean the same artist. A real
// server, so the path is parsed as in production.
func TestPickBellWithEncodedArtistID(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	userID, token := newPicksUser(t, pool, loc)
	otherID, otherToken := newPicksUser(t, pool, loc)
	pick := db.ArtistPick{AttractionID: "K8vBell", Name: "MJ Lenderman"}
	for _, id := range []uuid.UUID{userID, otherID} {
		if ok, err := db.AddArtistPick(ctx, pool, id, pick); err != nil || !ok {
			t.Fatal(ok, err)
		}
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
	srv := httptest.NewServer(r)
	defer srv.Close()

	do := func(method, path, tok string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b strings.Builder
		_, _ = bufio.NewReader(res.Body).WriteTo(&b)
		return res.StatusCode, b.String()
	}
	stored := func(id uuid.UUID) []string {
		t.Helper()
		rows, err := db.ListSubscribedArtists(ctx, pool, id)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, a := range rows {
			out = append(out, a.SpotifyArtistID)
		}
		slices.Sort(out)
		return out
	}
	want := func(step string, id uuid.UUID, ids ...string) {
		t.Helper()
		if got := stored(id); !slices.Equal(got, ids) {
			t.Fatalf("%s: stored %q, want %q", step, got, ids)
		}
	}
	bell := func(tok string) bool {
		t.Helper()
		code, body := do(http.MethodGet, "/api/me/picks", tok)
		if code != http.StatusOK {
			t.Fatalf("GET /picks: %d %s", code, body)
		}
		return strings.Contains(body, `"alerts":true`)
	}
	send := func(method, segment, tok string) {
		t.Helper()
		if code, body := do(method, "/api/me/subscribed-artists/"+segment, tok); code != http.StatusNoContent {
			t.Fatalf("%s %s: %d %s", method, segment, code, body)
		}
	}

	send(http.MethodPost, "tm:K8vBell", otherToken)
	for _, encoded := range []string{"tm%3AK8vBell", "tm%3aK8vBell"} {
		send(http.MethodPost, encoded, token)
		want("encoded on", userID, "tm:K8vBell")
		if !bell(token) {
			t.Errorf("%s: GET /picks says alerts are off", encoded)
		}
		// On through one spelling, off through the other, both ways.
		send(http.MethodDelete, "tm:K8vBell", token)
		want("literal off", userID)
		send(http.MethodPost, "tm:K8vBell", token)
		want("literal on", userID, "tm:K8vBell")
		send(http.MethodDelete, encoded, token)
		want("encoded off", userID)
		if bell(token) {
			t.Errorf("%s: bell still on after DELETE", encoded)
		}
		want("another person", otherID, "tm:K8vBell")
	}

	// Once, not twice: a literal percent sign survives.
	send(http.MethodPost, "a%2541", token)
	want("literal percent", userID, "a%41")
	send(http.MethodDelete, "a%2541", token)

	// A malformed escape never reaches the handler: net/http refuses the
	// request line. No client library will send one, so write it by hand.
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "%s /api/me/subscribed-artists/tm%%zz HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\nConnection: close\r\n\r\n", method, token)
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s bad escape: %d, want 400", method, res.StatusCode)
		}
		res.Body.Close()
		conn.Close()
	}
	want("bad escape", userID)
}

// The handler's own refusal, should a router ever hand it a bad escape.
func TestArtistIDParamRefusesABadEscape(t *testing.T) {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("artistID", "tm%zz")
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.URL.RawPath = "/tm%zz"
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	if id, err := artistIDParam(req); err == nil {
		t.Errorf("artistIDParam = %q, want an error", id)
	}
}
