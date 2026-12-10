package http

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/spotify"
)

// Retry-After is whole seconds, rounded up and never below one: a truncated
// or zero value invites a retry a moment before the client will send.
func TestWriteQuotaRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		until time.Time
		want  string
	}{
		{now.Add(time.Hour), "3600"},
		{now.Add(1500 * time.Millisecond), "2"},
		{now.Add(10 * time.Millisecond), "1"},
		{time.Time{}, "1"},
	} {
		w := httptest.NewRecorder()
		writeQuotaRetryAfter(w, tc.until, now)
		if got := w.Header().Get("Retry-After"); got != tc.want {
			t.Errorf("until %v: Retry-After %q, want %q", tc.until.Sub(now), got, tc.want)
		}
	}
}

// quotaSearchWire answers the token refresh and refuses every search with
// Spotify's quota 429, counting the searches that reached it.
type quotaSearchWire struct{ searches atomic.Int32 }

func (q *quotaSearchWire) RoundTrip(r *http.Request) (*http.Response, error) {
	h := http.Header{"Content-Type": []string{"application/json"}}
	if strings.Contains(r.URL.Host, "accounts.spotify.com") {
		return &http.Response{StatusCode: 200, Header: h, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"access_token":"at","token_type":"Bearer","expires_in":3600}`))}, nil
	}
	q.searches.Add(1)
	h.Set("Retry-After", "120")
	return &http.Response{StatusCode: 429, Header: h, Request: r,
		Body: io.NopCloser(strings.NewReader(`{"error":{"status":429,"reason":"QUOTA_EXCEEDED"}}`))}, nil
}

// A used-up Spotify quota is a 503 with a sentence a person can read and a
// Retry-After saying when the client will send again -- not a 502, because
// nothing is broken. The second search is refused the same way without
// reaching Spotify.
func TestSearchArtistsQuotaIs503(t *testing.T) {
	pool := adminTestPool(t)
	ctx := context.Background()
	key := make([]byte, 32)

	ct, nonce, err := auth.EncryptToken(key, []byte("refresh-token"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	id := uuid.New()
	if _, err := pool.Exec(ctx, `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce)
VALUES ($1, $2, 'Quota search', $3, $4)`, id, "quota-search-"+id.String(), ct, nonce); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id) })
	session := uuid.NewString() + uuid.NewString()
	if err := db.CreateSession(ctx, pool, db.Session{
		ID: uuid.NewString(), TokenHash: auth.HashSessionToken(session), UserID: id, ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}

	wire := &quotaSearchWire{}
	hc := &http.Client{Transport: wire}
	h := &SubscribedArtistsHandler{
		Pool:    pool,
		Spotify: spotify.NewClient(hc),
		Tokens:  &auth.TokenService{Pool: pool, EncKey: key, ClientID: "test", HTTPClient: hc},
	}
	r := chi.NewRouter()
	r.With(auth.RequireUser(pool)).Get("/me/artists/search", h.SearchArtists)

	for i := 1; i <= 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/me/artists/search?q=radiohead", nil)
		req.Header.Set("Authorization", "Bearer "+session)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("search %d = %d %q, want 503", i, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "Spotify search is busy right now, try again later") {
			t.Errorf("search %d body %q, want the readable message", i, w.Body.String())
		}
		secs, err := strconv.Atoi(w.Header().Get("Retry-After"))
		if err != nil || secs < 110 || secs > 120 {
			t.Errorf("search %d Retry-After %q, want ~120 (Spotify's own)", i, w.Header().Get("Retry-After"))
		}
	}
	if n := wire.searches.Load(); n != 1 {
		t.Errorf("%d searches reached Spotify, want 1: the second was sent despite the known quota", n)
	}
}
