package http

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/jobs"
	"github.com/peterho/concertfinder/internal/testdb"
)

// rowLoads counts the feed's loads of concert rows, which is what a cache hit
// saves, and runs a hook as each one finishes: after the rows are read and
// before the handler puts them in the cache.
type rowLoads struct {
	n     atomic.Int64
	after func()
}

type rowLoadKey struct{}

func (l *rowLoads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, rowLoadKey{}, strings.HasPrefix(d.SQL, "SELECT data FROM concerts WHERE dedup_key = ANY"))
}

func (l *rowLoads) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if is, _ := ctx.Value(rowLoadKey{}).(bool); is {
		l.n.Add(1)
		if f := l.after; f != nil {
			l.after = nil
			f()
		}
	}
}

type cachedFeed struct {
	t       *testing.T
	pool    *pgxpool.Pool // the scans' pool, untraced
	loads   *rowLoads
	loc     concerts.Location
	reader  *viewer
	scanner *viewer
	router  chi.Router
	start   time.Time
}

func newCachedFeed(t *testing.T) *cachedFeed {
	t.Helper()
	pool := testdb.Isolated(t, "../../migrations")
	f := &cachedFeed{t: t, pool: pool, loads: &rowLoads{},
		loc:     concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50},
		reader:  &viewer{label: "reader", artistID: "spotify-reader", spotify: true},
		scanner: &viewer{label: "scanner", artistID: "spotify-scanner", spotify: true},
		start:   time.Now().Add(20 * 24 * time.Hour).UTC().Truncate(time.Hour)}
	f.reader.userID, f.reader.token = newFeedUser(t, pool, f.reader)
	f.scanner.userID, f.scanner.token = newFeedUser(t, pool, f.scanner)

	cfg := pool.Config()
	cfg.ConnConfig.Tracer = f.loads
	traced, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	h := &ConcertsHandler{Pool: traced, FallbackLocation: f.loc, SnapshotStaleAfter: 6 * time.Hour, SnapshotCache: NewSnapshotCache(10)}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		r.Get("/concerts", h.Get)
	})
	f.router = r
	return f
}

func (f *cachedFeed) show(status string, asOf time.Time) concerts.Concert {
	c := concerts.Concert{
		Artist: concerts.ArtistRef{ID: "x", Name: "Act"}, Date: f.start, LocalDate: f.start.Format("2006-01-02"),
		Venue: "Cache Hall", City: "Washington", State: "DC", Latitude: f.loc.Latitude, Longitude: f.loc.Longitude,
		Status: status, AsOf: asOf, EventIDs: []string{"ID-CACHE"},
		Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://tm.example/x"}},
	}
	c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	return c
}

func (f *cachedFeed) scan(v *viewer, cs ...concerts.Concert) {
	f.t.Helper()
	if err := jobs.PersistScanResults(context.Background(), f.pool, v.userID, f.loc, jobs.FallbackLocation(f.loc), false, cs, true, nil); err != nil {
		f.t.Fatal(err)
	}
}

func (f *cachedFeed) status() string {
	f.t.Helper()
	rec := request(f.t, f.router, "GET", "/me/concerts", f.reader.token)
	if rec.Code != 200 {
		f.t.Fatalf("feed: %d %s", rec.Code, rec.Body.String())
	}
	ev, ok := decodeEvents(f.t, rec.Body.Bytes())["Cache Hall"]
	if !ok {
		f.t.Fatalf("feed has no Cache Hall: %s", rec.Body.String())
	}
	return ev.Status
}

// Somebody else's scan that changes no status leaves the reader's cached feed
// in place, or it would stop being a cache (CF-B43, fix round 1).
func TestAScanThatChangesNoStatusLeavesOtherPeoplesFeedsCached(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name string
		scan func(*cachedFeed) concerts.Concert
	}{
		{"same status, newer answer", func(f *cachedFeed) concerts.Concert {
			return f.show(concerts.StatusCanceled, now.Add(-time.Hour))
		}},
		{"older answer with another status, which the guard rejects", func(f *cachedFeed) concerts.Concert {
			return f.show("", now.Add(-3*time.Hour))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCachedFeed(t)
			f.scan(f.reader, f.show(concerts.StatusCanceled, now.Add(-2*time.Hour)))
			f.status()
			f.status()
			if n := f.loads.n.Load(); n != 1 {
				t.Fatalf("setup: two reads loaded the rows %d times, want 1", n)
			}
			f.scan(f.scanner, tc.scan(f))
			if got := f.status(); got != concerts.StatusCanceled {
				t.Errorf("status = %q, want canceled", got)
			}
			if n := f.loads.n.Load(); n != 1 {
				t.Errorf("the reader's rows were loaded %d times, want 1: the scan emptied their cache", n)
			}
		})
	}
}

// A change stored after the rows are read and before they are cached must not
// be cached over: the generation has to be read before the rows are.
func TestAStatusStoredWhileAFeedIsBeingAssembledIsNotCachedOver(t *testing.T) {
	f := newCachedFeed(t)
	now := time.Now()
	f.scan(f.reader, f.show("", now.Add(-2*time.Hour)))
	f.loads.after = func() { f.scan(f.scanner, f.show(concerts.StatusCanceled, now.Add(-time.Hour))) }
	if got := f.status(); got != "" {
		t.Fatalf("setup: the first read says %q; the change was meant to land after its rows", got)
	}
	if got := f.status(); got != concerts.StatusCanceled {
		t.Errorf("the next read says %q, want canceled", got)
	}
}
