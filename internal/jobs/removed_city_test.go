package jobs

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// A scan of a removed city writes nothing and does nothing further (CF-B49).

// oneShowTM answers every events request with one show at loc by the pick K1.
type oneShowTM struct{ day string }

func (s oneShowTM) RoundTrip(*http.Request) (*http.Response, error) {
	body := fmt.Sprintf(`{"page":{"totalPages":1},"_embedded":{"events":[{"id":"ev1","name":"Pick live",
"url":"https://www.ticketmaster.com/event/ev1","dates":{"start":{"localDate":%q,"localTime":"20:00:00"},"timezone":"America/Chicago"},
"_embedded":{"venues":[{"name":"The Room","city":{"name":"Chicago"},"location":{"latitude":"41.88","longitude":"-87.63"}}],
"attractions":[{"id":"K1","name":"Pick"}]}}]}}`, s.day)
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

type removedCityEnv struct {
	*noticeEnv
	u      uuid.UUID
	loc    concerts.Location
	cityID uuid.UUID
}

// newRemovedCityEnv is an account with a home, one city and a bell on a pick.
// With baselined, an earlier scan has covered the city, so a show found now is
// news.
func newRemovedCityEnv(t *testing.T, baselined bool) removedCityEnv {
	t.Helper()
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	e.home(u, 40.71, -74.01)
	loc := e.city(u, 41.88, -87.63)
	cities, err := db.ListUserCities(e.ctx, e.pool, u)
	if err != nil || len(cities) != 1 {
		t.Fatalf("cities: %v %v", cities, err)
	}
	if ok, err := db.SubscribeArtist(e.ctx, e.pool, u, "tm:K1", "Pick", 50); err != nil || !ok {
		t.Fatalf("subscribe: %v %v", ok, err)
	}
	if baselined {
		if err := db.WriteAlertBaselines(e.ctx, e.pool, u, LocationKey(loc), []string{"tm:K1"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	return removedCityEnv{noticeEnv: e, u: u, loc: loc, cityID: cities[0].ID}
}

func (e removedCityEnv) remove() {
	e.t.Helper()
	if ok, err := db.DeleteUserCity(e.ctx, e.pool, e.u, e.cityID, cityKey); err != nil || !ok {
		e.t.Fatalf("delete city: %v %v", ok, err)
	}
}

func (e removedCityEnv) count(q string) (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.ctx, q).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// scan runs the real worker. during runs after the scan has started and before
// it searches; it may cancel the job's context.
func (e removedCityEnv) scan(during func(cancel context.CancelFunc)) error {
	e.t.Helper()
	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(e.pool), &river.Config{})
	if err != nil {
		e.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	tm := ticketmaster.NewClient(&http.Client{Transport: oneShowTM{day: future(1)}}, "test")
	w := &ScanConcertsWorker{
		Pool:  e.pool,
		River: rc,
		Deps: func() concerts.SearchDeps {
			if during != nil {
				during(cancel)
			}
			return concerts.SearchDeps{Pool: e.pool, TM: tm, CacheTTL: time.Hour, Parallelism: 1}
		},
	}
	return w.Work(ctx, &river.Job[ScanConcertsArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   ScanConcertsArgs{UserID: e.u, Latitude: e.loc.Latitude, Longitude: e.loc.Longitude, RadiusMiles: e.loc.RadiusMiles},
	})
}

const (
	alertJobs = `SELECT count(*) FROM river_job WHERE kind IN ('send_instant_notify', 'send_push')`
	baselines = `SELECT count(*) FROM user_alert_baselines`
	known     = `SELECT count(*) FROM user_alert_known`
)

// The control for the tests below: with the city still there the same scan
// saves, baselines and alerts.
func TestScanOfAKeptCitySavesAndAlerts(t *testing.T) {
	e := newRemovedCityEnv(t, false)
	if err := e.scan(nil); err != nil {
		t.Fatal(err)
	}
	if !e.hasSnapshot(e.u, e.loc) || e.count(baselines) != 1 || e.count(known) == 0 {
		t.Fatalf("snapshot %v, baselines %d, known %d", e.hasSnapshot(e.u, e.loc), e.count(baselines), e.count(known))
	}
	e = newRemovedCityEnv(t, true)
	if err := e.scan(nil); err != nil {
		t.Fatal(err)
	}
	if n := e.count(alertJobs); n != 2 {
		t.Errorf("alert jobs = %d, want an email and a push", n)
	}
}

func TestScanOfACityRemovedMidScanLeavesNothing(t *testing.T) {
	for _, baselined := range []bool{false, true} {
		e := newRemovedCityEnv(t, baselined)
		before := e.count(baselines)
		if err := e.scan(func(context.CancelFunc) { e.remove() }); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if e.hasSnapshot(e.u, e.loc) {
			t.Errorf("baselined=%v: a removed city's scan wrote its show list back", baselined)
		}
		if n := e.count(alertJobs); n != 0 {
			t.Errorf("baselined=%v: %d alert jobs for a removed city", baselined, n)
		}
		if n, k := e.count(baselines), e.count(known); n != before || k != 0 {
			t.Errorf("baselined=%v: baselines %d (was %d), known %d", baselined, n, before, k)
		}
	}
}

func TestQueuedScanOfARemovedCityLeavesNothing(t *testing.T) {
	e := newRemovedCityEnv(t, true)
	e.remove()
	if err := e.scan(nil); err != nil {
		t.Fatalf("Work = %v, want nil", err)
	}
	if e.hasSnapshot(e.u, e.loc) || e.count(alertJobs) != 0 || e.count(known) != 0 {
		t.Errorf("snapshot %v, alert jobs %d, known %d; want nothing", e.hasSnapshot(e.u, e.loc), e.count(alertJobs), e.count(known))
	}
}

// An incomplete scan is retried, but not for a place that is gone.
func TestIncompleteScanOfARemovedCityIsNotRetried(t *testing.T) {
	e := newRemovedCityEnv(t, true)
	// Canceled mid-scan, so every artist is skipped.
	if err := e.scan(func(cancel context.CancelFunc) { cancel() }); err == nil {
		t.Fatal("control: an incomplete scan of a current city must return its error")
	}
	if err := e.scan(func(cancel context.CancelFunc) { e.remove(); cancel() }); err != nil {
		t.Errorf("Work = %v, want nil", err)
	}
	if e.hasSnapshot(e.u, e.loc) {
		t.Errorf("a removed city has a snapshot")
	}
}

// Someone with no saved location is scanned at the server's fallback, which the
// worker has to be told about.
func TestScanAtTheFallbackPlace(t *testing.T) {
	e := newRemovedCityEnv(t, false)
	u := e.cityUser(false)
	loc := concerts.Location{Latitude: 41.88, Longitude: -87.63, RadiusMiles: 50}
	tm := ticketmaster.NewClient(&http.Client{Transport: oneShowTM{day: future(1)}}, "test")
	w := &ScanConcertsWorker{
		Pool:     e.pool,
		Fallback: FallbackLocation{Latitude: loc.Latitude, Longitude: loc.Longitude, RadiusMiles: loc.RadiusMiles},
		Deps: func() concerts.SearchDeps {
			return concerts.SearchDeps{Pool: e.pool, TM: tm, CacheTTL: time.Hour, Parallelism: 1}
		},
	}
	job := &river.Job[ScanConcertsArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   ScanConcertsArgs{UserID: u, Latitude: loc.Latitude, Longitude: loc.Longitude, RadiusMiles: loc.RadiusMiles},
	}
	if err := w.Work(e.ctx, job); err != nil {
		t.Fatal(err)
	}
	if !e.hasSnapshot(u, loc) {
		t.Fatal("no snapshot at the fallback place")
	}
	if _, err := e.pool.Exec(e.ctx, `DELETE FROM user_concert_snapshots WHERE user_id = $1`, u); err != nil {
		t.Fatal(err)
	}
	e.home(u, 40.71, -74.01)
	if err := w.Work(e.ctx, job); err != nil {
		t.Fatal(err)
	}
	if e.hasSnapshot(u, loc) {
		t.Error("a scan of the fallback wrote a snapshot for someone with a saved home")
	}
}
