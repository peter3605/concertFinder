package http

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
	"github.com/peterho/concertfinder/internal/picks"
	"github.com/peterho/concertfinder/internal/testdb"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// CF-B42a fix round 2: a baseline says an artist's shows were searched in full
// (docs/specs/pick-alerts.md, "Covered"). Each test drives the real
// ScanConcertsWorker against a Ticketmaster stub and counts the jobs a real
// (insert-only) River client was given.

type coverageEnv struct {
	t      *testing.T
	pool   *pgxpool.Pool
	stub   *tmStub
	w      *jobs.ScanConcertsWorker
	userID uuid.UUID
	loc    concerts.Location
}

func newCoverageEnv(t *testing.T, shows map[string][]tmShow) *coverageEnv {
	t.Helper()
	pool := testdb.Isolated(t, "../../migrations")
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	stub := newTMStub(t, shows)
	guardOutbound(t)
	userID, _ := newPicksUser(t, pool, loc)
	if _, err := pool.Exec(context.Background(), `UPDATE users SET push_opt_in = true WHERE id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	w := picksScanWorker(pool, stub.client(), nil)
	w.River = rc
	return &coverageEnv{t: t, pool: pool, stub: stub, w: w, userID: userID, loc: loc}
}

func (e *coverageEnv) show(artist string, days int) tmShow {
	return tmShow{artist: artist, venue: "Venue " + artist + time.Now().AddDate(0, 0, days).Format("0102"), city: "Washington",
		lat: e.loc.Latitude, lng: e.loc.Longitude,
		localDate: time.Now().AddDate(0, 0, days).UTC().Format("2006-01-02")}
}

func (e *coverageEnv) pick(id string, age time.Duration) {
	e.t.Helper()
	ctx := context.Background()
	if ok, err := db.AddArtistPick(ctx, e.pool, e.userID, db.ArtistPick{AttractionID: id, Name: "Geese"}); err != nil || !ok {
		e.t.Fatal(ok, err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE user_artist_picks SET created_at = now() - make_interval(secs => $3) WHERE user_id=$1 AND attraction_id=$2`, e.userID, id, age.Seconds()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *coverageEnv) bell(id string) {
	e.t.Helper()
	if ok, err := db.SubscribeArtist(context.Background(), e.pool, e.userID, "tm:"+id, "Geese", 500); err != nil || !ok {
		e.t.Fatal(ok, err)
	}
}

func (e *coverageEnv) scan() {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), `DELETE FROM concert_cache WHERE cache_key NOT LIKE '%Kcached%'`); err != nil {
		e.t.Fatal(err)
	}
	runScan(e.t, e.w, e.userID, e.loc)
}

func (e *coverageEnv) n(q string) (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(context.Background(), q, e.userID).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *coverageEnv) baselines() int {
	return e.n(`SELECT count(*) FROM user_alert_baselines WHERE user_id = $1`)
}

func (e *coverageEnv) jobs() int {
	return e.n(`SELECT count(*) FROM river_job WHERE $1::uuid IS NOT NULL`)
}

func (e *coverageEnv) failedArtists() []string {
	e.t.Helper()
	snap, hit, err := db.GetConcertSnapshot(context.Background(), e.pool, e.userID, jobs.LocationKey(e.loc))
	if err != nil || !hit {
		e.t.Fatal(hit, err)
	}
	if !snap.Complete {
		e.t.Fatalf("snapshot is not complete: %+v", snap)
	}
	return snap.FailedArtists
}

func TestFailedLookupIsNotCoveredByACompleteScan(t *testing.T) {
	e := newCoverageEnv(t, nil)
	first := e.show("Geese", 20)
	e.stub.set(func() {
		e.stub.shows = map[string][]tmShow{"K8vGEESE": {first}}
		e.stub.failAttr = map[string]int{"K8vGEESE": 500}
	})
	e.pick("K8vGEESE", time.Hour)
	e.bell("K8vGEESE")

	e.scan() // Ticketmaster answers 500; the scan is still complete
	if got := e.failedArtists(); len(got) != 1 || got[0] != "tm:K8vGEESE" {
		t.Fatalf("failed_artists = %v, want [tm:K8vGEESE]", got)
	}
	if n := e.baselines(); n != 0 {
		t.Fatalf("baselines after a failed lookup = %d, want 0", n)
	}
	if n := e.jobs(); n != 0 {
		t.Fatalf("jobs after a failed lookup = %d", n)
	}

	e.stub.set(func() { e.stub.failAttr = nil })
	e.scan() // recovered: the listed show is noted, not announced
	if n := e.jobs(); n != 0 {
		t.Fatalf("the first full scan announced %d jobs", n)
	}
	if n := e.baselines(); n != 1 {
		t.Fatalf("baselines after the first full scan = %d, want 1", n)
	}

	e.stub.set(func() { e.stub.shows["K8vGEESE"] = append(e.stub.shows["K8vGEESE"], e.show("Geese", 25)) })
	e.scan()
	if n := e.jobs(); n != 2 { // one email, one push
		t.Fatalf("jobs for the next new show = %d, want 2", n)
	}
}

func TestPartialListingIsNotCoveredByACompleteScan(t *testing.T) {
	e := newCoverageEnv(t, nil)
	e.stub.set(func() {
		e.stub.shows = map[string][]tmShow{"K8vGEESE": {e.show("Geese", 20), e.show("Geese", 25)}}
		e.stub.perPage = map[string]int{"K8vGEESE": 1}
		e.stub.failFromPage = map[string]int{"K8vGEESE": 1}
	})
	// A pick reserves one permit and a second page needs another, so a pick
	// whose listing is cached (it costs none) makes room for it: the failure
	// under test is the page's, not the quota's.
	e.pick("Kcached", time.Hour)
	key := concerts.CachePrefixTicketmaster + "tm:Kcached:" + jobs.LocationKey(e.loc)
	if err := db.SaveCachedConcerts(context.Background(), e.pool, key, []byte("[]")); err != nil {
		t.Fatal(err)
	}
	e.pick("K8vGEESE", time.Hour)
	e.bell("K8vGEESE")

	e.scan() // page 0 arrives, page 1 fails
	if got := e.failedArtists(); len(got) != 1 || got[0] != "tm:K8vGEESE" {
		t.Fatalf("failed_artists = %v, want [tm:K8vGEESE]", got)
	}
	if n := e.baselines(); n != 0 {
		t.Fatalf("baselines after a partial listing = %d, want 0", n)
	}

	e.stub.set(func() { e.stub.failFromPage = nil })
	e.scan() // the show on page 1 is new to the baseline-less artist: noted
	if n := e.jobs(); n != 0 {
		t.Fatalf("the first full scan announced %d jobs", n)
	}
	e.stub.set(func() { // two pages again, so the permits still suffice
		e.stub.shows["K8vGEESE"] = append(e.stub.shows["K8vGEESE"], e.show("Geese", 30))
		e.stub.perPage["K8vGEESE"] = 2
	})
	e.scan()
	if n := e.jobs(); n != 2 {
		t.Fatalf("jobs for the next new show = %d, want 2", n)
	}
}

func TestBellAfterAFailedLookupWritesNoBaseline(t *testing.T) {
	e := newCoverageEnv(t, nil)
	e.stub.set(func() {
		e.stub.shows = map[string][]tmShow{"K8vGEESE": {e.show("Geese", 20)}}
		e.stub.failAttr = map[string]int{"K8vGEESE": 500}
	})
	e.pick("K8vGEESE", time.Hour) // older than the scan's grace, so only the failure can stop it
	e.scan()
	e.bell("K8vGEESE")
	if n := e.baselines(); n != 0 {
		t.Fatalf("baselines from a snapshot whose lookup failed = %d, want 0", n)
	}
}

const genreScanID = "KnvZfZ7vAeA"

func TestPickSeenInAGenreFeedIsNotBaselinedByTheBell(t *testing.T) {
	e := newCoverageEnv(t, nil)
	ctx := context.Background()
	if ok, err := db.AddGenrePick(ctx, e.pool, e.userID, db.GenrePick{GenreID: genreScanID, Name: "Rock"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	e.stub.set(func() {
		e.stub.genre = []genreShow{{tmShow: e.show("Geese", 20), attraction: "K8vGEESE"}}
		e.stub.shows = map[string][]tmShow{"K8vGEESE": {e.show("Geese", 20), e.show("Geese", 25)}}
	})
	e.scan() // the genre feed lists Geese's first show

	e.pick("K8vGEESE", 0)
	e.bell("K8vGEESE")
	if n := e.baselines(); n != 0 {
		t.Fatalf("an act in a genre feed baselined a current pick (%d baselines)", n)
	}
	e.scan() // the pick's first full scan finds a show past the genre horizon
	if n := e.jobs(); n != 0 {
		t.Fatalf("the pick's first full scan announced %d jobs", n)
	}
	if n := e.baselines(); n != 1 {
		t.Fatalf("baselines after the first full scan = %d, want 1", n)
	}
}

func TestPickMadeDuringAScanGetsNoBaselineFromItsGenreListing(t *testing.T) {
	e := newCoverageEnv(t, nil)
	ctx := context.Background()
	if ok, err := db.AddGenrePick(ctx, e.pool, e.userID, db.GenrePick{GenreID: genreScanID, Name: "Rock"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	e.stub.set(func() {
		e.stub.genre = []genreShow{{tmShow: e.show("Geese", 20), attraction: "K8vGEESE"}}
		// The pick and its bell arrive after the scan chose its targets and
		// before its genre listing answers.
		e.stub.onGenre = func() {
			e.pick("K8vGEESE", 0)
			e.bell("K8vGEESE")
		}
	})
	e.scan()
	if n := e.baselines(); n != 0 {
		t.Fatalf("a pick made mid-scan was baselined from a listing it was never searched in (%d)", n)
	}
	if n := e.jobs(); n != 0 {
		t.Fatalf("jobs = %d", n)
	}
}

func TestUnpickedArtistSeenOnlyInAGenreListingIsBaselined(t *testing.T) {
	e := newCoverageEnv(t, nil)
	ctx := context.Background()
	if ok, err := db.AddGenrePick(ctx, e.pool, e.userID, db.GenrePick{GenreID: genreScanID, Name: "Rock"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	e.stub.set(func() { e.stub.genre = []genreShow{{tmShow: e.show("Geese", 20), attraction: "K8vGEESE"}} })
	e.bell("K8vGEESE")
	e.scan()
	if n := e.baselines(); n != 1 {
		t.Fatalf("baselines = %d, want 1", n)
	}
	if n := e.jobs(); n != 0 {
		t.Fatalf("jobs = %d", n)
	}
}

// A bell that is on must not read as off because its lookup failed: the
// handler answers 500 (the POST is idempotent, so a retry is safe).
func TestAddPickAnswers500WhenTheAlertLookupFails(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	_, token := newPicksUser(t, pool, loc)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"K8vMJL","name":"MJ Lenderman","classifications":[{"primary":true,"segment":{"name":"Music"},"genre":{"name":"Rock"}}],"upcomingEvents":{"_total":4}}`)
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	h := &ArtistPicksHandler{Pool: pool, Picks: &picks.Service{TM: ticketmaster.NewClient(&http.Client{Transport: hostRewrite{base: base}}, "test-key")}}
	r := chi.NewRouter()
	r.Route("/me", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		r.Post("/picks", h.Add)
	})
	// Adding a pick never touches this table; only the alert lookup does.
	if _, err := pool.Exec(context.Background(), `ALTER TABLE user_subscribed_artists RENAME TO user_subscribed_artists_gone`); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/me/picks", strings.NewReader(`{"attraction_id":"K8vMJL"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d body %s, want 500", rec.Code, rec.Body.String())
	}
}
