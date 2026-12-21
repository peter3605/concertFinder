package fallback

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/rate"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

type fixedResolver string

func (r fixedResolver) ResolveOfficialURL(context.Context, string) (string, error) {
	return string(r), nil
}

// With Songkick gone (CF-B40) the chain is the resolver and the artist's own
// site: an artist Ticketmaster missed gets its show from the homepage's
// JSON-LD, and the scan spends quota on no source but Ticketmaster.
func TestChainFindsASmallArtistWithoutSongkick(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping database-backed test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool, "../../migrations"); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
			return
		}
		_, _ = w.Write([]byte(tourPageHTML))
	}))
	defer srv.Close()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM concert_cache WHERE cache_key LIKE 'page:'||$1||'%'`, srv.URL)
	})

	userID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce)
		VALUES ($1, $2, 'Test User', '\x00', '\x00')`, userID, "spotify-"+userID.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })

	ledger := &rate.Ledger{Pool: pool, Caps: rate.Caps{Ticketmaster: 100, TicketmasterAccount: 5000}}
	rs := ledger.ReserveAll(ctx, userID, 10)
	defer rs.Release(ctx)
	scanCtx, cancel := context.WithTimeout(rate.NewContext(ctx, rs), 30*time.Second)
	defer cancel()

	chain := &Chain{
		Pool:     pool,
		Fetcher:  &Fetcher{HTTP: srv.Client(), Pool: pool, UA: UserAgent, last: newLRU(10), rob: newRobotsCache()},
		Resolver: fixedResolver(srv.URL),
	}
	got := chain.FindEvents(scanCtx, concerts.Target{ID: "sp-small", Name: "Test Artist"}, concerts.Location{})
	if len(got) != 2 {
		t.Fatalf("want the 2 JSON-LD events from the artist's site, got %d: %+v", len(got), got)
	}
	for _, c := range got {
		if c.Artist.ID != "sp-small" {
			t.Errorf("event carries artist ID %q, want the target's", c.Artist.ID)
		}
	}

	var other int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM rate_ledger WHERE user_id = $1 AND source <> 'ticketmaster'`, userID).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if other != 0 {
		t.Errorf("rate_ledger holds %d rows for a source other than ticketmaster", other)
	}
	for _, s := range rs.Stats() {
		if s.Source != rate.SourceTicketmaster {
			t.Errorf("reservation tracks %q; only ticketmaster is quota-tracked", s.Source)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonReply(body string) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

// The whole path, through concerts.Search: Ticketmaster has no attraction, the
// real MusicBrainz client resolves the homepage, and the show comes from its
// JSON-LD. The one Ticketmaster call is the only thing charged.
func TestSearchFindsASmallArtistThroughMusicBrainz(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping database-backed test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool, "../../migrations"); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
			return
		}
		_, _ = w.Write([]byte(tourPageHTML))
	}))
	defer srv.Close()

	userID := uuid.New()
	artistID := "sp-" + userID.String()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce)
		VALUES ($1, $2, 'Test User', '\x00', '\x00')`, userID, "spotify-"+userID.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1`, userID)
		_, _ = pool.Exec(bg, `DELETE FROM artist_resolutions WHERE spotify_artist_id = $1`, artistID)
		_, _ = pool.Exec(bg, `DELETE FROM concert_cache WHERE cache_key LIKE 'page:'||$1||'%'`, srv.URL)
	})

	mb := NewMusicBrainzClient(UserAgent)
	mbCalls := 0
	mb.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		mbCalls++
		if r.URL.Host != "musicbrainz.org" {
			t.Errorf("resolver called %s", r.URL.Host)
		}
		if strings.HasSuffix(r.URL.Path, "/artist") {
			return jsonReply(`{"artists":[{"id":"mbid-1","score":100,"name":"Test Artist"}]}`)
		}
		return jsonReply(`{"relations":[{"type":"official homepage","url":{"resource":"` + srv.URL + `"}}]}`)
	})}
	tm := ticketmaster.NewClient(&http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		return jsonReply(`{"_embedded":{"attractions":[]}}`)
	})}, "test-key")

	ledger := &rate.Ledger{Pool: pool, Caps: rate.Caps{Ticketmaster: 100, TicketmasterAccount: 5000}}
	rs := ledger.ReserveAll(ctx, userID, 10)
	got, err := concerts.Search(rate.NewContext(ctx, rs), concerts.SearchDeps{
		Pool: pool, TM: tm, CacheTTL: time.Hour, Parallelism: 1, MinFallbackScore: 2,
		Fallback: &Chain{
			Pool:     pool,
			Fetcher:  &Fetcher{HTTP: srv.Client(), Pool: pool, UA: UserAgent, last: newLRU(10), rob: newRobotsCache()},
			Resolver: mb,
		},
	}, []concerts.Target{{ID: artistID, Name: "Test Artist", Score: 3}}, concerts.Location{})
	rs.Release(ctx)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want the 2 JSON-LD events, got %d: %+v", len(got), got)
	}
	if mbCalls != 2 {
		t.Errorf("MusicBrainz called %d times, want 2 (search, then url-rels)", mbCalls)
	}

	rows, err := pool.Query(ctx, `SELECT source, count FROM rate_ledger WHERE user_id = $1`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			t.Fatal(err)
		}
		seen[s] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen["ticketmaster"] != 1 {
		t.Errorf("rate_ledger = %v, want only ticketmaster charged for its one call", seen)
	}
}
