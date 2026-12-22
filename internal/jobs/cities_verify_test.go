package jobs

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/db"
)

// CF-B47a verification: the send lock's edges and the digest without cities.

// holdSendLock takes WithSendLock's lock in a transaction of the test's own and
// returns the transaction's backend pid and a release.
func (e *noticeEnv) holdSendLock(u uuid.UUID, ch db.Channel) (int, func()) {
	e.t.Helper()
	tx, err := e.pool.Begin(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := tx.Exec(e.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('send:' || $1::text || ':' || $2::text, 0))`, u, string(ch)); err != nil {
		e.t.Fatal(err)
	}
	var pid int
	if err := tx.QueryRow(e.ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		e.t.Fatal(err)
	}
	return pid, func() { _ = tx.Rollback(e.ctx) }
}

// A job waiting on the lock gives up with its context, and hands its
// connection back.
func TestSendLockWaitEndsWithTheContextAndLeaksNoConnection(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	_, release := e.holdSendLock(u, db.ChannelEmail)
	defer release()
	before := e.pool.Stat().AcquiredConns()

	ctx, cancel := context.WithTimeout(e.ctx, 300*time.Millisecond)
	defer cancel()
	ran := false
	err := db.WithSendLock(ctx, e.pool, u, db.ChannelEmail, func(context.Context) error { ran = true; return nil })
	if err == nil || ran {
		t.Fatalf("err %v, ran %v: want the wait to end with the context", err, ran)
	}
	// A connection broken by the cancel is destroyed in the background; wait
	// for what is asserted, bounded.
	deadline := time.Now().Add(5 * time.Second)
	for e.pool.Stat().AcquiredConns() != before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := e.pool.Stat().AcquiredConns(); after != before {
		t.Errorf("acquired connections %d -> %d: the waiter's connection was not returned", before, after)
	}
}

// A holder whose connection dies (a crashed process) releases the lock.
func TestSendLockIsReleasedWhenTheHoldersConnectionDies(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	pid, release := e.holdSendLock(u, db.ChannelPush)
	defer release()
	if _, err := e.pool.Exec(e.ctx, `SELECT pg_terminate_backend($1)`, pid); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
	defer cancel()
	ran := false
	if err := db.WithSendLock(ctx, e.pool, u, db.ChannelPush, func(context.Context) error { ran = true; return nil }); err != nil || !ran {
		t.Fatalf("err %v, ran %v: the lock outlived its connection", err, ran)
	}
}

// The lock is per (user, channel): email held does not stop push, and one
// user's held lock does not stop another user's email.
func TestSendLockBlocksNeitherTheOtherChannelNorAnotherUser(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	other := e.cityUser(false)
	e.device(u, "tok")
	c := e.futureShow("Act", "2027-03-04", "")
	_, release := e.holdSendLock(u, db.ChannelEmail)
	defer release()

	ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
	defer cancel()
	var calls atomic.Int32
	pw := &SendPushWorker{Pool: e.pool, APNs: apnsClient(t, &calls)}
	if err := pw.Work(ctx, &river.Job[SendPushArgs]{JobRow: &rivertype.JobRow{}, Args: SendPushArgs{UserID: u, DedupKeys: []string{c.DedupKey}}}); err != nil {
		t.Fatalf("push while email is held: %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("%d pushes, want 1", calls.Load())
	}
	mail := &capturingMail{}
	iw := &SendInstantNotifyWorker{Pool: e.pool, Sender: mail, UnsubscribeBase: "https://example.test", UnsubscribeToken: func(uuid.UUID) string { return "tok" }}
	if err := iw.Work(ctx, &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{}, Args: SendInstantNotifyArgs{UserID: other, DedupKeys: []string{c.DedupKey}}}); err != nil {
		t.Fatalf("another user's email while this one's is held: %v", err)
	}
	if len(mail.msgs) != 1 {
		t.Errorf("%d emails to the other user, want 1", len(mail.msgs))
	}
}

// The digest and an instant alert are one channel: racing on one key, one
// email names it.
func TestDigestAndInstantNotifyRacingOnOneKeySendItOnce(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	home := e.home(u, 40.71, -74.01)
	c := e.show(showOpts{artist: "Racing Act", day: "2027-03-04", startsIn: 30 * 24 * time.Hour})
	e.snapshot(u, home, c)
	mail := &slowMail{delay: 300 * time.Millisecond}
	dw := &SendDigestWorker{Pool: e.pool, Sender: mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }, Fallback: FallbackLocation{Latitude: 1, Longitude: 1, RadiusMiles: 50}}
	iw := &SendInstantNotifyWorker{Pool: e.pool, Sender: mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }}

	ctx, inTime := e.sendsAtOnce()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := dw.Work(ctx, &river.Job[SendDigestArgs]{JobRow: &rivertype.JobRow{}, Args: SendDigestArgs{UserID: u}}); err != nil {
			t.Error(err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := iw.Work(ctx, &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{}, Args: SendInstantNotifyArgs{UserID: u, DedupKeys: []string{c.DedupKey}}}); err != nil {
			t.Error(err)
		}
	}()
	wg.Wait()
	inTime()
	// Either job may win; the loser must find the key recorded and send
	// nothing.
	if len(mail.msgs) != 1 || !strings.Contains(mail.msgs[0].Text, "Racing Act") {
		t.Errorf("%d emails, want one naming the show", len(mail.msgs))
	}
	var n int
	_ = e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_digest_sent WHERE user_id = $1 AND channel = 'email'`, u).Scan(&n)
	if n != 1 {
		t.Errorf("recorded %d, want 1", n)
	}
}

// A failed send under the lock records nothing and releases the lock; the
// retry sends and records once.
func TestFailedSendUnderTheLockIsRetriedAndSendsOnce(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.cityUser(false)
	c := e.futureShow("Retry Act", "2027-03-04", "")
	e.mail.fail = 1
	w := &SendInstantNotifyWorker{Pool: e.pool, Sender: e.mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }}
	job := &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{}, Args: SendInstantNotifyArgs{UserID: u, DedupKeys: []string{c.DedupKey}}}
	if err := w.Work(e.ctx, job); err == nil {
		t.Fatal("first attempt: want the send error")
	}
	ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
	defer cancel()
	if err := w.Work(ctx, job); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if err := w.Work(ctx, job); err != nil {
		t.Fatalf("third run: %v", err)
	}
	if len(e.mail.msgs) != 1 {
		t.Errorf("%d emails, want 1", len(e.mail.msgs))
	}
	var n int
	_ = e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_digest_sent WHERE user_id = $1`, u).Scan(&n)
	if n != 1 {
		t.Errorf("recorded %d, want 1", n)
	}
}

// An account without cities gets the digest it got before: a city row with no
// snapshot, or one at the home place, changes nothing in the message.
func TestDigestWithoutCitiesIsUnchangedByCityRowsThatAddNothing(t *testing.T) {
	render := func(addCities func(e *noticeEnv, u uuid.UUID)) (string, string, string) {
		e := newNoticeEnv(t)
		u := e.cityUser(false)
		home := e.home(u, 40.71, -74.01)
		day := 24 * time.Hour
		a := e.show(showOpts{artist: "Second Act", day: "2027-03-05", startsIn: 40 * day})
		b := e.show(showOpts{artist: "First Act", day: "2027-03-03", startsIn: 20 * day})
		// Snapshot order is the order the digest has always kept.
		e.snapshot(u, home, b, a)
		addCities(e, u)
		e.digestFor(u)
		if len(e.mail.msgs) != 1 {
			t.Fatalf("%d digests, want 1", len(e.mail.msgs))
		}
		m := e.mail.msgs[0]
		return m.Subject, m.Text, m.HTML
	}
	s0, t0, h0 := render(func(*noticeEnv, uuid.UUID) {})
	s1, t1, h1 := render(func(e *noticeEnv, u uuid.UUID) {
		e.city(u, 41.88, -87.63) // no snapshot
		e.city(u, 40.71, -74.01) // the home place
	})
	if s0 != s1 || t0 != t1 || h0 != h1 {
		t.Errorf("digest changed:\n--- none\n%s\n--- with rows\n%s", t0, t1)
	}
}
