package jobs

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/email"
)

// Extra cities (CF-B47a): the nightly fanout, the digest, the send lock and the
// janitor. Who may have cities: docs/decisions/0003.

// cityUser makes an account with no Spotify identity (spotify false) or one
// with one. Every account opts into email and push and holds one artist pick,
// so the fanout has a reason to scan it.
func (e *noticeEnv) cityUser(spotify bool) uuid.UUID {
	e.t.Helper()
	id := uuid.New()
	var sp any
	if spotify {
		sp = "sp-" + id.String()
	}
	if _, err := e.pool.Exec(e.ctx, `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce, email, digest_opt_in, instant_notify_opt_in, push_opt_in)
VALUES ($1, $2, 'City Test', ''::bytea, ''::bytea, $3, true, true, true)`, id, sp, "c-"+id.String()+"@example.test"); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO user_artist_picks (user_id, attraction_id, name) VALUES ($1, 'K1', 'Pick')`, id); err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO sessions (id, user_id, token_hash, expires_at, last_seen_at) VALUES ($1, $2, $3, now() + interval '1 day', now())`,
		uuid.NewString(), id, uuid.NewString()); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *noticeEnv) home(u uuid.UUID, lat, lng float64) concerts.Location {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO user_locations (user_id, latitude, longitude, radius_miles) VALUES ($1, $2, $3, 50)`, u, lat, lng); err != nil {
		e.t.Fatal(err)
	}
	return concerts.Location{Latitude: lat, Longitude: lng, RadiusMiles: 50}
}

func (e *noticeEnv) city(u uuid.UUID, lat, lng float64) concerts.Location {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label) VALUES ($1, $2, $3, 50, 'City')`, u, lat, lng); err != nil {
		e.t.Fatal(err)
	}
	return concerts.Location{Latitude: lat, Longitude: lng, RadiusMiles: 50}
}

func (e *noticeEnv) snapshot(u uuid.UUID, loc concerts.Location, cs ...concerts.Concert) {
	e.t.Helper()
	keys := make([]string, len(cs))
	for i, c := range cs {
		keys[i] = c.DedupKey
	}
	refs, _ := json.Marshal(concerts.RefsOf(cs))
	if err := upsertSnapshot(e.ctx, e.pool, db.ConcertSnapshot{
		UserID: u, LocationKey: LocationKey(loc), DedupKeys: keys, ComputedAt: e.now, Complete: true, ArtistRefs: refs,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *noticeEnv) hasSnapshot(u uuid.UUID, loc concerts.Location) bool {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_concert_snapshots WHERE user_id = $1 AND location_key = $2`, u, LocationKey(loc)).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n > 0
}

func TestFanoutScansHomeAndCitiesForAnAccountWithoutSpotify(t *testing.T) {
	e := newNoticeEnv(t)
	plain := e.cityUser(false)
	home := e.home(plain, 40.71, -74.01)
	c1 := e.city(plain, 41.88, -87.63)
	c2 := e.city(plain, 34.05, -118.24)
	spot := e.cityUser(true)
	shome := e.home(spot, 45.52, -122.68)
	e.city(spot, 47.61, -122.33) // ignored: a Spotify account's

	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(e.pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	w := &FanoutScanConcertsWorker{Pool: e.pool, Client: rc, Fallback: FallbackLocation{Latitude: 1, Longitude: 1, RadiusMiles: 50}}
	if err := w.Work(e.ctx, &river.Job[FanoutScanConcertsArgs]{JobRow: &rivertype.JobRow{}}); err != nil {
		t.Fatal(err)
	}

	scanned := map[uuid.UUID]map[string]bool{}
	rows, err := e.pool.Query(e.ctx, `SELECT args FROM river_job WHERE kind = 'scan_concerts'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var a ScanConcertsArgs
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatal(err)
		}
		if scanned[a.UserID] == nil {
			scanned[a.UserID] = map[string]bool{}
		}
		scanned[a.UserID][LocationKey(concerts.Location{Latitude: a.Latitude, Longitude: a.Longitude, RadiusMiles: a.RadiusMiles})] = true
	}
	want := map[string]bool{LocationKey(home): true, LocationKey(c1): true, LocationKey(c2): true}
	if got := scanned[plain]; len(got) != 3 || !got[LocationKey(home)] || !got[LocationKey(c1)] || !got[LocationKey(c2)] {
		t.Errorf("account without Spotify: scanned %v, want %v", got, want)
	}
	if got := scanned[spot]; len(got) != 1 || !got[LocationKey(shome)] {
		t.Errorf("Spotify account with cities rows: scanned %v, want its home only", got)
	}
}

func (e *noticeEnv) digestFor(u uuid.UUID) {
	e.t.Helper()
	w := &SendDigestWorker{Pool: e.pool, Sender: e.mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" },
		Fallback:         FallbackLocation{Latitude: 1, Longitude: 1, RadiusMiles: 50}}
	if err := w.Work(e.ctx, &river.Job[SendDigestArgs]{JobRow: &rivertype.JobRow{}, Args: SendDigestArgs{UserID: u}}); err != nil {
		e.t.Fatalf("digest: %v", err)
	}
}

func TestDigestUnionsCitiesOnceAndSkipsACityWithoutASnapshot(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	home := e.home(u, 40.71, -74.01)
	c1 := e.city(u, 41.88, -87.63)
	e.city(u, 34.05, -118.24) // no snapshot yet
	day := 24 * time.Hour
	both := e.show(showOpts{artist: "Both Cities Act", day: "2027-03-04", startsIn: 30 * day})
	onlyHome := e.show(showOpts{artist: "Home Act", day: "2027-03-05", startsIn: 40 * day})
	onlyC1 := e.show(showOpts{artist: "Chicago Act", day: "2027-03-03", startsIn: 20 * day})
	e.snapshot(u, home, both, onlyHome)
	e.snapshot(u, c1, onlyC1, both)

	e.digestFor(u)
	if len(e.mail.msgs) != 1 {
		t.Fatalf("%d digests, want 1", len(e.mail.msgs))
	}
	txt := e.mail.msgs[0].Text
	for _, name := range []string{"Both Cities Act", "Home Act", "Chicago Act"} {
		if n := strings.Count(txt, name); n != 1 {
			t.Errorf("%q appears %d times, want once:\n%s", name, n, txt)
		}
	}
	if i, j := strings.Index(txt, "Chicago Act"), strings.Index(txt, "Home Act"); i > j {
		t.Errorf("not in date order:\n%s", txt)
	}
}

func TestDigestIgnoresASpotifyAccountsCities(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(true)
	home := e.home(u, 40.71, -74.01)
	c := e.city(u, 41.88, -87.63)
	atHome := e.futureShow("Home Act", "2027-03-05", "")
	inCity := e.futureShow("Chicago Act", "2027-03-03", "")
	e.snapshot(u, home, atHome)
	e.snapshot(u, c, inCity)

	e.digestFor(u)
	if len(e.mail.msgs) != 1 {
		t.Fatalf("%d digests, want 1", len(e.mail.msgs))
	}
	if txt := e.mail.msgs[0].Text; !strings.Contains(txt, "Home Act") || strings.Contains(txt, "Chicago Act") {
		t.Errorf("a Spotify account's digest must hold home only:\n%s", txt)
	}
}

// slowMail holds each send open, which is what lets a second job reach the
// unsent filter before the first has recorded anything, if nothing stops it.
type slowMail struct {
	mu    sync.Mutex
	msgs  []email.Message
	delay time.Duration
}

func (s *slowMail) Send(_ context.Context, m email.Message) error {
	time.Sleep(s.delay)
	s.mu.Lock()
	s.msgs = append(s.msgs, m)
	s.mu.Unlock()
	return nil
}

func TestTwoInstantNotifyJobsForOneKeySendItOnce(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	c := e.futureShow("Racing Act", "2027-03-04", "")
	mail := &slowMail{delay: 300 * time.Millisecond}
	w := &SendInstantNotifyWorker{Pool: e.pool, Sender: mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }}

	ctx, inTime := e.sendsAtOnce()
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := SendInstantNotifyArgs{UserID: u, DedupKeys: []string{c.DedupKey}}
			if err := w.Work(ctx, &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{}, Args: args}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	inTime()
	if len(mail.msgs) != 1 {
		t.Errorf("%d emails for one key, want 1", len(mail.msgs))
	}
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_digest_sent WHERE user_id = $1 AND channel = 'email'`, u).Scan(&n); err != nil || n != 1 {
		t.Errorf("recorded %d times (err %v), want once", n, err)
	}
}

func TestTwoPushJobsForOneKeySendItOnce(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	e.device(u, "tok")
	c := e.futureShow("Racing Act", "2027-03-04", "")
	var calls atomic.Int32
	client := apnsClient(t, &calls)
	inner := client.HTTPClient.Transport
	client.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		time.Sleep(300 * time.Millisecond)
		return inner.RoundTrip(r)
	})}
	w := &SendPushWorker{Pool: e.pool, APNs: client}

	ctx, inTime := e.sendsAtOnce()
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := SendPushArgs{UserID: u, DedupKeys: []string{c.DedupKey}}
			if err := w.Work(ctx, &river.Job[SendPushArgs]{JobRow: &rivertype.JobRow{}, Args: args}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	inTime()
	if calls.Load() != 1 {
		t.Errorf("%d pushes for one key, want 1", calls.Load())
	}
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_digest_sent WHERE user_id = $1 AND channel = 'push'`, u).Scan(&n); err != nil || n != 1 {
		t.Errorf("recorded %d times (err %v), want once", n, err)
	}
}

func TestJanitorKeepsACurrentCitysOldSnapshotAndPrunesTheRest(t *testing.T) {
	e := newNoticeEnv(t)
	plain := e.cityUser(false)
	e.home(plain, 40.71, -74.01)
	kept := e.city(plain, 41.88, -87.63)
	gone := e.city(plain, 34.05, -118.24) // deleted below, once its snapshot is written
	spot := e.cityUser(true)
	e.home(spot, 45.52, -122.68)
	spotCity := e.city(spot, 47.61, -122.33)

	old := func(u uuid.UUID, loc concerts.Location) {
		e.snapshot(u, loc)
		if _, err := e.pool.Exec(e.ctx, `UPDATE user_concert_snapshots SET updated_at = now() - interval '40 days' WHERE user_id = $1 AND location_key = $2`, u, LocationKey(loc)); err != nil {
			t.Fatal(err)
		}
	}
	old(plain, kept)
	old(plain, gone)
	old(spot, spotCity)
	if _, err := e.pool.Exec(e.ctx, `DELETE FROM user_cities WHERE user_id = $1 AND latitude = $2`, plain, gone.Latitude); err != nil {
		t.Fatal(err)
	}

	if err := (&JanitorWorker{Pool: e.pool}).Work(e.ctx, &river.Job[JanitorArgs]{}); err != nil {
		t.Fatal(err)
	}
	if !e.hasSnapshot(plain, kept) {
		t.Error("an old snapshot of a current city was pruned")
	}
	if e.hasSnapshot(plain, gone) {
		t.Error("an old snapshot of a deleted city was kept")
	}
	if e.hasSnapshot(spot, spotCity) {
		t.Error("an old snapshot of a Spotify account's city was kept")
	}
}
