package jobs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// CF-B42: what an artist alert already knows
// (docs/decisions/0001-what-an-alert-already-knows.md). These drive the
// worker's real alert step against a real database, with a fake in place of
// River so the jobs it would have enqueued can be counted.

type fakeInserter struct{ email, push [][]string }

func (f *fakeInserter) Insert(_ context.Context, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	switch a := args.(type) {
	case SendInstantNotifyArgs:
		f.email = append(f.email, a.DedupKeys)
	case SendPushArgs:
		f.push = append(f.push, a.DedupKeys)
	}
	return nil, nil
}

var alertLoc = concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}

type alertEnv struct {
	t    *testing.T
	pool *pgxpool.Pool
	user db.User
}

func newAlertEnv(t *testing.T, email, push bool) *alertEnv {
	t.Helper()
	pool := testdb.Isolated(t, "../../migrations")
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce, email, instant_notify_opt_in, push_opt_in)
VALUES ($1, NULL, 'alerts', $2, $3, 'alerts-test@example.com', $4, $5)`, id, []byte{}, []byte{}, email, push); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	u, err := db.GetUserByID(context.Background(), pool, id)
	if err != nil {
		t.Fatal(err)
	}
	return &alertEnv{t: t, pool: pool, user: u}
}

func (e *alertEnv) setOptIns(email, push bool) {
	e.t.Helper()
	if _, err := e.pool.Exec(context.Background(), `UPDATE users SET instant_notify_opt_in=$2, push_opt_in=$3 WHERE id=$1`, e.user.ID, email, push); err != nil {
		e.t.Fatal(err)
	}
	u, err := db.GetUserByID(context.Background(), e.pool, e.user.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	e.user = u
}

func (e *alertEnv) pick(attraction string, age time.Duration) {
	e.t.Helper()
	ctx := context.Background()
	if ok, err := db.AddArtistPick(ctx, e.pool, e.user.ID, db.ArtistPick{AttractionID: attraction, Name: "Artist " + attraction}); err != nil || !ok {
		e.t.Fatalf("add pick: %v %v", ok, err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE user_artist_picks SET created_at = now() - make_interval(secs => $3) WHERE user_id=$1 AND attraction_id=$2`, e.user.ID, attraction, age.Seconds()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *alertEnv) bell(attraction string) {
	e.t.Helper()
	ok, err := db.SubscribeArtist(context.Background(), e.pool, e.user.ID, "tm:"+attraction, "Artist "+attraction, 500)
	if err != nil || !ok {
		e.t.Fatalf("subscribe: %v %v", ok, err)
	}
}

func show(attraction, day string) concerts.Concert {
	d, _ := time.Parse("2006-01-02", day)
	return concerts.Concert{
		DedupKey: "show-" + attraction + "-" + day,
		Date:     d,
		Artist:   concerts.ArtistRef{ID: "tm:" + attraction, Name: "Artist " + attraction},
	}
}

func future(n int) string { return time.Now().AddDate(0, 0, 30+n).Format("2006-01-02") }

// store writes what a scan persists: concerts rows and the snapshot.
func (e *alertEnv) store(loc concerts.Location, found []concerts.Concert, complete bool, computedAt time.Time) {
	e.t.Helper()
	ctx := context.Background()
	keys := make([]string, len(found))
	rows := make([]db.ConcertRow, len(found))
	for i, c := range found {
		keys[i] = c.DedupKey
		rows[i] = db.ConcertRow{DedupKey: c.DedupKey, Data: []byte(`{}`), EventDate: c.Date}
	}
	if err := db.UpsertConcerts(ctx, e.pool, rows); err != nil {
		e.t.Fatal(err)
	}
	refs := mustJSON(concerts.RefsOf(found))
	if err := db.UpsertConcertSnapshot(ctx, e.pool, db.ConcertSnapshot{
		UserID: e.user.ID, LocationKey: LocationKey(loc), DedupKeys: keys, ComputedAt: computedAt,
		Complete: complete, ArtistRefs: refs,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *alertEnv) scan(loc concerts.Location, found []concerts.Concert, complete bool, targets ...string) *fakeInserter {
	e.t.Helper()
	f := &fakeInserter{}
	var ts []concerts.Target
	for _, id := range targets {
		ts = append(ts, concerts.Target{ID: id})
	}
	notifyAlerts(context.Background(), e.pool, f, e.user, found, loc, complete, ts, nil)
	return f
}

func (e *alertEnv) baselines() int {
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM user_alert_baselines WHERE user_id=$1`, e.user.ID).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func wantJobs(t *testing.T, name string, got [][]string, want ...string) {
	t.Helper()
	if len(want) == 0 {
		if len(got) != 0 {
			t.Errorf("%s: enqueued %v, want nothing", name, got)
		}
		return
	}
	if len(got) != 1 || len(got[0]) != len(want) || got[0][0] != want[0] {
		t.Errorf("%s: enqueued %v, want one job for %v", name, got, want)
	}
}

func TestAlertAnnouncesNewShowOnlyWithAnAlert(t *testing.T) {
	e := newAlertEnv(t, true, true)
	a, b := show("A", future(1)), show("B", future(2))
	e.bell("A")
	e.pick("A", time.Hour)
	// B is picked but has no bell.
	e.pick("B", time.Hour)
	e.store(alertLoc, nil, true, time.Now().Add(-time.Minute))
	e.scan(alertLoc, nil, true, "tm:A", "tm:B") // baselines the bell'd pick
	if e.baselines() != 1 {
		t.Fatalf("baselines = %d, want 1 (only the bell)", e.baselines())
	}
	f := e.scan(alertLoc, []concerts.Concert{a, b}, true, "tm:A", "tm:B")
	wantJobs(t, "email", f.email, a.DedupKey)
	wantJobs(t, "push", f.push, a.DedupKey)
	if len(f.email[0]) != 1 {
		t.Errorf("the pick without a bell was announced: %v", f.email)
	}
}

func TestAlertTurnedOnWithShowsAnnouncesOnlyTheNewOne(t *testing.T) {
	e := newAlertEnv(t, true, true)
	old1, old2 := show("A", future(1)), show("A", future(2))
	e.pick("A", time.Hour)
	e.store(alertLoc, []concerts.Concert{old1, old2}, true, time.Now())
	e.bell("A") // baseline and known come from the feed already held
	fresh := show("A", future(3))
	f := e.scan(alertLoc, []concerts.Concert{old1, old2, fresh}, true, "tm:A")
	wantJobs(t, "email", f.email, fresh.DedupKey)
	wantJobs(t, "push", f.push, fresh.DedupKey)
}

func TestAlertTurnedOnBeforeAnyScanAnnouncesNothingFirst(t *testing.T) {
	e := newAlertEnv(t, true, true)
	e.pick("A", 0)
	e.bell("A")
	old := show("A", future(1))
	f := e.scan(alertLoc, []concerts.Concert{old}, true, "tm:A")
	wantJobs(t, "email", f.email)
	wantJobs(t, "push", f.push)
	fresh := show("A", future(2))
	f = e.scan(alertLoc, []concerts.Concert{old, fresh}, true, "tm:A")
	wantJobs(t, "email", f.email, fresh.DedupKey)
}

func TestAlertPickOlderThanCompleteSnapshotIsCovered(t *testing.T) {
	e := newAlertEnv(t, true, true)
	e.pick("A", time.Hour)
	e.store(alertLoc, nil, true, time.Now()) // a complete scan that found nothing by A
	e.bell("A")
	if e.baselines() != 1 {
		t.Fatalf("baselines = %d, want 1: the pick predates the scan that found nothing", e.baselines())
	}
	fresh := show("A", future(1))
	f := e.scan(alertLoc, []concerts.Concert{fresh}, true, "tm:A")
	wantJobs(t, "email", f.email, fresh.DedupKey)
}

func TestAlertPickMadeDuringTheScanIsNotCovered(t *testing.T) {
	e := newAlertEnv(t, true, true)
	e.pick("A", time.Minute) // made inside the 5 minutes before the snapshot
	e.store(alertLoc, nil, true, time.Now())
	e.bell("A")
	if e.baselines() != 0 {
		t.Fatalf("baselines = %d, want 0: the scan may have missed the pick", e.baselines())
	}
}

func TestAlertIncompleteScanNotesAndBaselinesNothing(t *testing.T) {
	e := newAlertEnv(t, true, true)
	e.bell("A")
	s := show("A", future(1))
	f := e.scan(alertLoc, []concerts.Concert{s}, false, "tm:A")
	wantJobs(t, "email", f.email)
	wantJobs(t, "push", f.push)
	if e.baselines() != 0 {
		t.Errorf("an incomplete scan wrote %d baselines", e.baselines())
	}
	// The show was noted, so the complete scan that follows does not announce it.
	f = e.scan(alertLoc, []concerts.Concert{s}, true, "tm:A")
	wantJobs(t, "email after complete", f.email)
	if e.baselines() != 1 {
		t.Errorf("complete scan wrote %d baselines, want 1", e.baselines())
	}
}

func TestAlertNewLocationOrRadiusAnnouncesNothingFirst(t *testing.T) {
	e := newAlertEnv(t, true, true)
	e.bell("A")
	s := show("A", future(1))
	e.scan(alertLoc, []concerts.Concert{s}, true, "tm:A")
	for name, loc := range map[string]concerts.Location{
		"new city":     {Latitude: 40.7, Longitude: -74.0, RadiusMiles: 50},
		"other radius": {Latitude: alertLoc.Latitude, Longitude: alertLoc.Longitude, RadiusMiles: 100},
	} {
		other := show("A", future(5))
		f := e.scan(loc, []concerts.Concert{s, other}, true, "tm:A")
		wantJobs(t, name+" email", f.email)
		wantJobs(t, name+" push", f.push)
		later := show("A", future(6))
		f = e.scan(loc, []concerts.Concert{s, other, later}, true, "tm:A")
		wantJobs(t, name+" next scan", f.email, later.DedupKey)
	}
}

func TestAlertChannelSwitchedOnLaterStartsFromNow(t *testing.T) {
	email := func(f *fakeInserter) [][]string { return f.email }
	push := func(f *fakeInserter) [][]string { return f.push }
	for _, tc := range []struct {
		name         string
		emailOn, pOn bool
		later        func(*fakeInserter) [][]string // the channel switched on afterwards
	}{
		{"push on later", true, false, push},
		{"email on later", false, true, email},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAlertEnv(t, tc.emailOn, tc.pOn)
			e.bell("A")
			e.scan(alertLoc, nil, true, "tm:A") // baseline
			meanwhile := show("A", future(1))
			f := e.scan(alertLoc, []concerts.Concert{meanwhile}, true, "tm:A")
			wantJobs(t, "off channel", tc.later(f))
			e.setOptIns(true, true)
			f = e.scan(alertLoc, []concerts.Concert{meanwhile}, true, "tm:A")
			wantJobs(t, "found meanwhile", tc.later(f))
			next := show("A", future(2))
			f = e.scan(alertLoc, []concerts.Concert{meanwhile, next}, true, "tm:A")
			wantJobs(t, "next new show", tc.later(f), next.DedupKey)
		})
	}
}

func TestAlertKnownTableErrorAnnouncesNothing(t *testing.T) {
	e := newAlertEnv(t, true, true)
	e.bell("A")
	e.scan(alertLoc, nil, true, "tm:A")
	if _, err := e.pool.Exec(context.Background(), `DROP TABLE user_alert_known`); err != nil {
		t.Fatal(err)
	}
	f := e.scan(alertLoc, []concerts.Concert{show("A", future(1))}, true, "tm:A")
	wantJobs(t, "email", f.email)
	wantJobs(t, "push", f.push)
}

// The pick grace period (db) and the scan budget are one number seen from two
// packages.
func TestPickScanGraceIsScanBudget(t *testing.T) {
	if db.PickScanGrace != ScanBudget {
		t.Errorf("db.PickScanGrace = %v, ScanBudget = %v", db.PickScanGrace, ScanBudget)
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
