package jobs

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
)

// CF-B42 beside CF-B43 and CF-B47, from the scan's alert step to the sending
// workers: what was queued is what the real email and push jobs are given.

type alertSendEnv struct {
	*noticeEnv
	user   db.User
	pushes atomic.Int32
	push   *SendPushWorker
}

func newAlertSendEnv(t *testing.T) *alertSendEnv {
	e := &alertSendEnv{noticeEnv: newNoticeEnv(t)}
	id := e.noticeEnv.user(userOpts{instant: true, push: true})
	e.device(id, "tok")
	u, err := db.GetUserByID(e.ctx, e.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	e.user = u
	if ok, err := db.SubscribeArtist(e.ctx, e.pool, id, "tm:A", "Artist A", 50); err != nil || !ok {
		t.Fatal(ok, err)
	}
	e.push = &SendPushWorker{Pool: e.pool, APNs: apnsClient(t, &e.pushes)}
	return e
}

func (e *alertSendEnv) scan(loc concerts.Location, found ...concerts.Concert) *fakeInserter {
	e.t.Helper()
	f := &fakeInserter{}
	notifyAlerts(e.ctx, e.pool, f, e.user, found, loc, true, []concerts.Target{{ID: "tm:A"}}, nil)
	return f
}

func (e *alertSendEnv) send(f *fakeInserter) {
	e.t.Helper()
	mail := &SendInstantNotifyWorker{Pool: e.pool, Sender: e.mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }}
	for _, keys := range f.email {
		if err := mail.Work(e.ctx, &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{}, Args: SendInstantNotifyArgs{UserID: e.user.ID, DedupKeys: keys}}); err != nil {
			e.t.Fatal(err)
		}
	}
	for _, keys := range f.push {
		if err := e.push.Work(e.ctx, &river.Job[SendPushArgs]{JobRow: &rivertype.JobRow{}, Args: SendPushArgs{UserID: e.user.ID, DedupKeys: keys}}); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *alertSendEnv) byA(day string) concerts.Concert {
	e.t.Helper()
	c := e.show(showOpts{artist: "Artist A", day: day, startsIn: 30 * 24 * time.Hour})
	c.Artist.ID = "tm:A"
	return c
}

// Home and an extra city, both baselined, find one new show before either job
// has run: both scans queue it and each channel sends it once.
func TestAlertShowFoundByHomeAndACityIsSentOncePerChannel(t *testing.T) {
	e := newAlertSendEnv(t)
	city := concerts.Location{Latitude: 39.2904, Longitude: -76.6122, RadiusMiles: 50}
	e.scan(alertLoc)
	e.scan(city)
	s := e.byA("2027-03-04")
	home, there := e.scan(alertLoc, s), e.scan(city, s)
	wantJobs(t, "email from home", home.email, s.DedupKey)
	wantJobs(t, "email from the city", there.email, s.DedupKey)
	e.send(home)
	e.send(there)
	if n := len(e.mail.msgs); n != 1 {
		t.Errorf("%d emails, want 1", n)
	}
	if n := e.pushes.Load(); n != 1 {
		t.Errorf("%d pushes, want 1", n)
	}
}

// A listing of the old date can still be in a cached answer after Ticketmaster
// moved the show. Whatever the scan queues, the replaced row reaches nobody
// and is not recorded as sent; the new date is announced.
func TestAlertForAReplacedShowReachesNobody(t *testing.T) {
	e := newAlertSendEnv(t)
	e.scan(alertLoc)
	old, moved := e.byA("2027-03-04"), e.byA("2027-03-11")
	if _, err := e.pool.Exec(e.ctx, `UPDATE concerts SET superseded_by = $2 WHERE dedup_key = $1`, old.DedupKey, moved.DedupKey); err != nil {
		t.Fatal(err)
	}
	e.send(e.scan(alertLoc, old))
	if len(e.mail.msgs) != 0 || e.pushes.Load() != 0 {
		t.Errorf("a replaced show was announced: %d emails, %d pushes", len(e.mail.msgs), e.pushes.Load())
	}
	for _, ch := range []db.Channel{db.ChannelEmail, db.ChannelPush} {
		if got := e.sentKeys(e.user.ID, ch, old.DedupKey); len(got) != 0 {
			t.Errorf("%s: a replaced show was recorded as sent", ch)
		}
	}
	e.send(e.scan(alertLoc, old, moved))
	if len(e.mail.msgs) != 1 || e.pushes.Load() != 1 {
		t.Errorf("the new date: %d emails, %d pushes, want 1 and 1", len(e.mail.msgs), e.pushes.Load())
	}
}
