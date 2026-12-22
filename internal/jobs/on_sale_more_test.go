package jobs

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/email"
)

// Independent cases for the on-sale reminder (CF-B44b): the home a person
// chose, what changes between queuing and sending, two sends at once, and a
// move made by the code a scan runs.

func TestOnSaleReminderUsesTheHomeAPersonSaved(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	c := e.listing(saleShow{artist: "Local", onSaleIn: time.Hour})
	e.alert(u, "tm:L")
	e.exec(`INSERT INTO user_locations (user_id, latitude, longitude, radius_miles) VALUES ($1, 45.5, -122.6, 25)`, u)
	home := concerts.Location{Latitude: 45.5, Longitude: -122.6, RadiusMiles: 25}
	e.snapshot(u, LocationKey(home), map[string]concerts.Concert{"tm:L": c})
	e.remind()
	if got := e.mailTo(u); len(got) != 1 {
		t.Fatalf("%d emails, want 1", len(got))
	}
	// The reminder is its own ledger: the alert for a new show is not used up.
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_digest_sent WHERE user_id = $1`, u).Scan(&n); err != nil || n != 0 {
		t.Errorf("user_digest_sent rows = %d (%v), want none", n, err)
	}
}

func TestOnSaleReminderAsksAgainBeforeSending(t *testing.T) {
	e := newSaleEnv(t)
	switchedOff := e.user(userOpts{instant: true})
	unsaved := e.user(userOpts{instant: true})
	bellOff := e.user(userOpts{instant: true})
	canceled := e.user(userOpts{instant: true})
	c := e.listing(saleShow{artist: "Fickle", onSaleIn: 3 * time.Hour})
	d := e.listing(saleShow{artist: "Doomed", venue: "Hall", onSaleIn: 3 * time.Hour})
	e.save(switchedOff, c, time.Hour)
	e.save(unsaved, c, time.Hour)
	e.save(canceled, d, time.Hour)
	e.alert(bellOff, "tm:F")
	e.snapshot(bellOff, homeKey(), map[string]concerts.Concert{"tm:F": c})

	w, q := e.workers()
	q.hold = true
	e.run(w)
	if len(q.queued) != 4 {
		t.Fatalf("queued %+v, want four", q.queued)
	}
	e.exec(`UPDATE users SET instant_notify_opt_in = false WHERE id = $1`, switchedOff)
	e.exec(`DELETE FROM user_saved_concerts WHERE user_id = $1`, unsaved)
	e.exec(`DELETE FROM user_subscribed_artists WHERE user_id = $1`, bellOff)
	e.listing(saleShow{artist: "Doomed", venue: "Hall", onSaleIn: 3 * time.Hour, status: concerts.StatusCanceled, asOfIn: time.Minute})
	for _, a := range q.queued {
		if err := q.run(e.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.mail.msgs) != 0 {
		t.Errorf("sent what was no longer owed: %+v", e.mail.msgs)
	}
}

func TestTwoOnSaleSendsAtOnceSendOneMessage(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	e.save(u, e.listing(saleShow{artist: "Racer", onSaleIn: time.Hour}), time.Hour)
	_, q := e.workers()
	ctx, inTime := e.sendsAtOnce()
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = q.run(ctx, SendOnSaleReminderArgs{UserID: u, Channel: string(db.ChannelEmail)})
		}()
	}
	wg.Wait()
	inTime()
	for _, err := range errs {
		if err != nil {
			t.Errorf("send: %v", err)
		}
	}
	if len(e.mail.msgs) != 1 {
		t.Errorf("%d emails, want 1", len(e.mail.msgs))
	}
}

func (e *saleEnv) move(from, to concerts.Concert) {
	e.t.Helper()
	if err := db.MoveSaves(e.ctx, e.pool, from.DedupKey, to.DedupKey, from.LocalDate, e.now); err != nil {
		e.t.Fatal(err)
	}
}

// remindedThenMoved is a person reminded about a show that then moved to April.
func remindedThenMoved(t *testing.T) (*saleEnv, uuid.UUID) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	x := e.listing(saleShow{artist: "Departed", onSaleIn: time.Hour})
	e.save(u, x, time.Hour)
	e.remind()
	e.move(x, e.listing(saleShow{artist: "Departed", day: "2027-04-09", onSaleIn: time.Hour}))
	if len(e.mail.msgs) != 1 {
		t.Fatalf("%d emails about the first show, want 1", len(e.mail.msgs))
	}
	return e, u
}

func TestShowBookedIntoAMovedShowsNightGetsItsOwnReminder(t *testing.T) {
	e, u := remindedThenMoved(t)
	e.save(u, e.listing(saleShow{artist: "Newcomer", onSaleIn: 2 * time.Hour}), time.Hour)
	e.remind()
	if got := e.mailTo(u); len(got) != 2 || !strings.Contains(got[1], "Newcomer") {
		t.Errorf("emails = %q, want a second one about Newcomer", got)
	}
}

func TestShowBookedIntoAMovedShowsNightThatMovesToo(t *testing.T) {
	for name, sentFirst := range map[string]bool{"not yet sent": false, "already sent": true} {
		t.Run(name, func(t *testing.T) {
			e, u := remindedThenMoved(t)
			z := e.listing(saleShow{artist: "Newcomer", onSaleIn: 2 * time.Hour})
			e.save(u, z, time.Hour)
			if sentFirst {
				e.remind()
			}
			e.move(z, e.listing(saleShow{artist: "Newcomer", day: "2027-05-07", onSaleIn: 2 * time.Hour}))
			e.remind()
			e.remind()
			got := e.mailTo(u)
			if len(got) != 2 || !strings.Contains(got[1], "Newcomer") {
				t.Errorf("emails = %q, want one about each show", got)
			}
		})
	}
}

func TestActOfTheSameEventStaysCoveredWhenTheOtherMoves(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	a := e.listing(saleShow{artist: "Headliner", onSaleIn: time.Hour, eventID: "ev-bill"})
	e.save(u, a, time.Hour)
	e.remind()
	b := e.listing(saleShow{artist: "Opener", onSaleIn: time.Hour, eventID: "ev-bill"})
	e.save(u, b, time.Hour)
	e.move(a, e.listing(saleShow{artist: "Headliner", day: "2027-04-09", onSaleIn: time.Hour, eventID: "ev-bill"}))
	if q := e.remind(); len(q.queued) != 0 || len(e.mail.msgs) != 1 {
		t.Errorf("the act still on the old day was reminded: %+v, %d emails", q.queued, len(e.mail.msgs))
	}
}

// sendingHook does something while a message is on its way.
type sendingHook struct {
	MailSender
	during func()
}

func (s sendingHook) Send(ctx context.Context, m email.Message) error {
	s.during()
	return s.MailSender.Send(ctx, m)
}

func TestShowMovedDuringTheSendGetsNoSecondOnSaleReminder(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	old := e.listing(saleShow{artist: "Midflight", onSaleIn: time.Hour})
	e.save(u, old, time.Hour)
	w, q := e.workers()
	q.worker.Sender = sendingHook{MailSender: e.mail, during: func() {
		e.move(old, e.listing(saleShow{artist: "Midflight", day: "2027-04-09", onSaleIn: time.Hour}))
	}}
	e.run(w)
	if len(e.mail.msgs) != 1 {
		t.Fatalf("%d emails, want 1", len(e.mail.msgs))
	}
	if again := e.remind(); len(again.queued) != 0 || len(e.mail.msgs) != 1 {
		t.Errorf("reminded again after moving mid-send: %+v, %d emails", again.queued, len(e.mail.msgs))
	}
}

// The move is found and made by ApplyMoves, as after a scan. The unreminded
// saver shows the moved row is one that is otherwise reminded about.
func TestShowMovedByAScanGetsNoSecondOnSaleReminder(t *testing.T) {
	e := newSaleEnv(t)
	saver := e.user(userOpts{instant: true})
	holder := e.user(userOpts{instant: true})
	old := e.listing(saleShow{artist: "Drifter", onSaleIn: 2 * time.Hour})
	e.save(saver, old, time.Hour)
	e.alert(holder, "tm:D")
	e.snapshot(holder, homeKey(), map[string]concerts.Concert{"tm:D": old})
	e.remind()
	if len(e.mail.msgs) != 2 {
		t.Fatalf("%d emails before the move, want 2", len(e.mail.msgs))
	}

	moved := e.listing(saleShow{artist: "Drifter", day: "2027-04-09", onSaleIn: 3 * time.Hour, asOfIn: time.Minute})
	row, err := concerts.RowOf(moved)
	if err != nil {
		t.Fatal(err)
	}
	concerts.ApplyMoves(e.ctx, e.pool, []db.ConcertRow{row})
	var to *string
	if err := e.pool.QueryRow(e.ctx, `SELECT superseded_by FROM concerts WHERE dedup_key = $1`, old.DedupKey).Scan(&to); err != nil || to == nil || *to != moved.DedupKey {
		t.Fatalf("the scan did not move the show: %v %v", to, err)
	}
	e.snapshot(holder, homeKey(), map[string]concerts.Concert{"tm:D": moved})
	late := e.user(userOpts{instant: true})
	e.save(late, moved, time.Minute)
	e.remind()
	if a, b, c := len(e.mailTo(saver)), len(e.mailTo(holder)), len(e.mailTo(late)); a != 1 || b != 1 || c != 1 {
		t.Errorf("emails: saver %d, holder %d, late saver %d; want one each", a, b, c)
	}
}

// Two acts of one Ticketmaster event that move apart are still one show: the
// second act's move carries the reminder of the first, which left earlier.
func TestActsOfOneEventMovedToDifferentDaysAreRemindedOnce(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	a := e.listing(saleShow{artist: "Headliner", onSaleIn: time.Hour, eventID: "ev-bill"})
	e.save(u, a, time.Hour)
	e.remind()
	b := e.listing(saleShow{artist: "Opener", onSaleIn: time.Hour, eventID: "ev-bill"})
	e.save(u, b, time.Hour)
	e.move(a, e.listing(saleShow{artist: "Headliner", day: "2027-04-09", onSaleIn: time.Hour, eventID: "ev-bill"}))
	e.move(b, e.listing(saleShow{artist: "Opener", day: "2027-05-07", onSaleIn: time.Hour, eventID: "ev-bill"}))
	if q := e.remind(); len(q.queued) != 0 || len(e.mail.msgs) != 1 {
		t.Errorf("reminded again: %+v, %d emails", q.queued, len(e.mail.msgs))
	}
}

// A move that has not committed when the send records must be waited for, or
// the record lands on the old key and the new one is owed again.
func TestRecordingAnOnSaleReminderWaitsForAMoveUnderWay(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	old := e.listing(saleShow{artist: "Overlap", onSaleIn: time.Hour})
	moved := e.listing(saleShow{artist: "Overlap", day: "2027-04-09", onSaleIn: time.Hour})
	tx, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(e.ctx) }()
	if _, err := tx.Exec(e.ctx, `UPDATE concerts SET superseded_by = $2 WHERE dedup_key = $1`, old.DedupKey, moved.DedupKey); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- db.RecordShowNotices(e.ctx, e.pool, u, db.ChannelEmail, []db.NoticeKey{{DedupKey: old.DedupKey, Kind: db.NoticeOnSale}})
	}()
	// A slow machine can only make this miss a fault, never invent one.
	select {
	case err := <-done:
		t.Fatalf("recorded without waiting for the move (err %v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(e.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{old.DedupKey, moved.DedupKey} {
		if n := e.ledgerRows(u, k); n != 1 {
			t.Errorf("%d ledger rows for %s, want 1", n, k)
		}
	}
}

func (e *saleEnv) ledgerRows(u uuid.UUID, key string) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_show_notices WHERE user_id = $1 AND dedup_key = $2`, u, key).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// Status notices are recorded as before: only under the key that was sent.
func TestStatusNoticeIsStillRecordedUnderItsOwnKeyOnly(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	old := e.listing(saleShow{artist: "Stayer", onSaleIn: time.Hour})
	moved := e.listing(saleShow{artist: "Stayer", day: "2027-04-09", onSaleIn: time.Hour})
	e.move(old, moved)
	if err := db.RecordShowNotices(e.ctx, e.pool, u, db.ChannelEmail, []db.NoticeKey{{DedupKey: old.DedupKey, Kind: db.NoticePostponed}}); err != nil {
		t.Fatal(err)
	}
	if a, b := e.ledgerRows(u, old.DedupKey), e.ledgerRows(u, moved.DedupKey); a != 1 || b != 0 {
		t.Errorf("rows: old %d, new %d; want 1 and 0", a, b)
	}
}
