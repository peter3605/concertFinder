package jobs

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"strings"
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
	"github.com/peterho/concertfinder/internal/push"
)

// A canceled show is in none of the digest, the instant alert and push, is not
// recorded as sent, and is announced if it returns to normal (CF-B43).

// futureShow stores a future show and returns it; status "" is normal.
func (e *noticeEnv) futureShow(artist, day, status string) concerts.Concert {
	e.t.Helper()
	return e.show(showOpts{artist: artist, day: day, status: status, changedAgo: time.Hour, startsIn: 30 * 24 * time.Hour})
}

func (e *noticeEnv) setStatus(c concerts.Concert, status string) {
	e.t.Helper()
	// Through the real upsert, with an answer newer than the stored one.
	c.Status = status
	c.AsOf = e.now.Add(time.Hour)
	c.EventIDs = []string{"EV-" + c.DedupKey[:8]} // a Ticketmaster answer, not the fallback's
	row, err := concerts.RowOf(c)
	if err != nil {
		e.t.Fatal(err)
	}
	row.EventDate = e.now.Add(30 * 24 * time.Hour)
	if err := db.UpsertConcerts(e.ctx, e.pool, []db.ConcertRow{row}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *noticeEnv) sentKeys(u uuid.UUID, ch db.Channel, keys ...string) map[string]struct{} {
	e.t.Helper()
	unsent, err := db.FilterUnsentDedupKeys(e.ctx, e.pool, u, ch, keys)
	if err != nil {
		e.t.Fatal(err)
	}
	sent := map[string]struct{}{}
	for _, k := range keys {
		if _, ok := unsent[k]; !ok {
			sent[k] = struct{}{}
		}
	}
	return sent
}

func TestDigestLeavesOutACanceledShowAndAnnouncesItIfItReturns(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{digest: true})
	live := e.futureShow("Live Act", "2027-03-04", "")
	gone := e.futureShow("Gone Act", "2027-03-05", concerts.StatusCanceled)

	fallback := FallbackLocation{Latitude: 45.5, Longitude: -122.6, RadiusMiles: 50}
	loc := concerts.Location{Latitude: fallback.Latitude, Longitude: fallback.Longitude, RadiusMiles: fallback.RadiusMiles}
	snapshot := func(cs ...concerts.Concert) {
		keys := make([]string, len(cs))
		for i, c := range cs {
			keys[i] = c.DedupKey
		}
		refs, _ := json.Marshal(concerts.RefsOf(cs))
		if err := db.UpsertConcertSnapshot(e.ctx, e.pool, db.ConcertSnapshot{
			UserID: u, LocationKey: LocationKey(loc), DedupKeys: keys, ComputedAt: e.now, Complete: true, ArtistRefs: refs,
		}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot(live, gone)
	digest := func() {
		w := &SendDigestWorker{Pool: e.pool, Sender: e.mail, UnsubscribeBase: "https://example.test",
			UnsubscribeToken: func(uuid.UUID) string { return "tok" }, Fallback: fallback}
		if err := w.Work(e.ctx, &river.Job[SendDigestArgs]{JobRow: &rivertype.JobRow{}, Args: SendDigestArgs{UserID: u}}); err != nil {
			t.Fatalf("digest: %v", err)
		}
	}
	digest()
	if len(e.mail.msgs) != 1 {
		t.Fatalf("%d digests", len(e.mail.msgs))
	}
	if txt := e.mail.msgs[0].Text; !strings.Contains(txt, "Live Act") || strings.Contains(txt, "Gone Act") {
		t.Errorf("digest should list the live show and not the canceled one:\n%s", txt)
	}
	sent := e.sentKeys(u, db.ChannelEmail, live.DedupKey, gone.DedupKey)
	if _, ok := sent[live.DedupKey]; !ok {
		t.Error("the live show was not recorded as sent")
	}
	if _, ok := sent[gone.DedupKey]; ok {
		t.Error("a canceled show was recorded as sent: it would never be announced if it returned")
	}

	e.setStatus(gone, "") // it returns to normal
	digest()
	if len(e.mail.msgs) != 2 || !strings.Contains(e.mail.msgs[1].Text, "Gone Act") {
		t.Errorf("a show that returned to normal was not announced: %d digests", len(e.mail.msgs))
	}
}

func TestInstantAlertSkipsAShowCanceledBetweenQueueingAndSending(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})
	a := e.futureShow("Still On", "2027-03-04", "")
	b := e.futureShow("Called Off", "2027-03-05", "")
	// Queued while both were normal; then one was canceled.
	e.setStatus(b, concerts.StatusCanceled)

	w := &SendInstantNotifyWorker{Pool: e.pool, Sender: e.mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }}
	args := SendInstantNotifyArgs{UserID: u, DedupKeys: []string{a.DedupKey, b.DedupKey}}
	if err := w.Work(e.ctx, &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{}, Args: args}); err != nil {
		t.Fatal(err)
	}
	if len(e.mail.msgs) != 1 || strings.Contains(e.mail.msgs[0].Text, "Called Off") || !strings.Contains(e.mail.msgs[0].Text, "Still On") {
		t.Fatalf("alert = %+v", e.mail.msgs)
	}
	if _, ok := e.sentKeys(u, db.ChannelEmail, b.DedupKey)[b.DedupKey]; ok {
		t.Error("the canceled show was recorded as sent")
	}
	// Only canceled keys queued: nothing is mailed at all.
	e.mail.msgs = nil
	args = SendInstantNotifyArgs{UserID: u, DedupKeys: []string{b.DedupKey}}
	if err := w.Work(e.ctx, &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{}, Args: args}); err != nil || len(e.mail.msgs) != 0 {
		t.Errorf("only a canceled show queued: err %v, %d emails", err, len(e.mail.msgs))
	}
	// It returns to normal and is announced then.
	e.setStatus(b, "")
	if err := w.Work(e.ctx, &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{}, Args: args}); err != nil || len(e.mail.msgs) != 1 {
		t.Errorf("a show that returned to normal was not announced: err %v, %d emails", err, len(e.mail.msgs))
	}
}

// apnsClient is a real push.Client whose HTTP transport is a stub: no network.
func apnsClient(t *testing.T, calls *atomic.Int32) *push.Client {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	c, err := push.New(push.Config{KeyID: "K", TeamID: "T", BundleID: "b.example", Environment: "sandbox,production",
		P8Key: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))})
	if err != nil {
		t.Fatal(err)
	}
	c.HTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	})}
	return c
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPushSkipsAShowCanceledBetweenQueueingAndSending(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{push: true})
	e.device(u, "tok")
	a := e.futureShow("Still On", "2027-03-04", "")
	b := e.futureShow("Called Off", "2027-03-05", "")
	e.setStatus(b, concerts.StatusCanceled)

	var calls atomic.Int32
	w := &SendPushWorker{Pool: e.pool, APNs: apnsClient(t, &calls)}
	run := func(keys ...string) {
		t.Helper()
		if err := w.Work(e.ctx, &river.Job[SendPushArgs]{JobRow: &rivertype.JobRow{}, Args: SendPushArgs{UserID: u, DedupKeys: keys}}); err != nil {
			t.Fatal(err)
		}
	}
	run(a.DedupKey, b.DedupKey)
	if calls.Load() != 1 {
		t.Errorf("%d pushes, want one (for the live show only)", calls.Load())
	}
	sent := e.sentKeys(u, db.ChannelPush, a.DedupKey, b.DedupKey)
	if _, ok := sent[b.DedupKey]; ok {
		t.Error("the canceled show was recorded as pushed")
	}
	if _, ok := sent[a.DedupKey]; !ok {
		t.Error("the live show was not recorded as pushed")
	}
	calls.Store(0)
	run(b.DedupKey)
	if calls.Load() != 0 {
		t.Error("a push went out for a canceled show")
	}
	e.setStatus(b, "")
	run(b.DedupKey)
	if calls.Load() != 1 {
		t.Errorf("a show that returned to normal was not pushed: %d", calls.Load())
	}
}

// Choosing, at scan time: a canceled show is not among the keys queued.
func TestScanDoesNotQueueACanceledShowForAnAlert(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true, push: true})
	if ok, err := db.SubscribeArtist(e.ctx, e.pool, u, "spotify-artist", "The Band", 50); err != nil || !ok {
		t.Fatalf("subscribe: %v %v", ok, err)
	}
	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(e.pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mk := func(name, day, status string) concerts.Concert {
		c := concerts.Concert{
			Artist: concerts.ArtistRef{ID: "spotify-artist", Name: name}, Date: e.now.Add(48 * time.Hour),
			LocalDate: day, Venue: "The Room", City: "Portland", Status: status,
		}
		c.DedupKey = concerts.DedupKey(name, day, c.Venue, c.City)
		return c
	}
	live, gone := mk("The Band", "2027-03-04", ""), mk("The Band Again", "2027-03-05", concerts.StatusCanceled)
	// Both are by the subscribed artist ID, as a scan's results are.
	w := &ScanConcertsWorker{Pool: e.pool, River: rc}
	// The artist is already baselined here, or nothing would be announced (CF-B42).
	loc := concerts.Location{Latitude: 45.5152, Longitude: -122.6784, RadiusMiles: 50}
	if err := db.WriteAlertBaselines(e.ctx, e.pool, u, LocationKey(loc), []string{"spotify-artist"}, nil); err != nil {
		t.Fatal(err)
	}
	w.enqueueNotifications(e.ctx, db.User{ID: u, InstantNotifyOptIn: true, Email: "x@example.test", PushOptIn: true}, []concerts.Concert{live, gone}, loc, true, nil, nil)

	rows, err := e.pool.Query(e.ctx, `SELECT kind, args FROM river_job WHERE kind IN ('send_instant_notify', 'send_push')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var kind string
		var args []byte
		if err := rows.Scan(&kind, &args); err != nil {
			t.Fatal(err)
		}
		seen++
		if !strings.Contains(string(args), live.DedupKey) || strings.Contains(string(args), gone.DedupKey) {
			t.Errorf("%s queued with %s", kind, args)
		}
	}
	if seen != 2 {
		t.Errorf("%d alert jobs queued, want an email and a push for the live show", seen)
	}
	_ = context.Background
}
