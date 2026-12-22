package jobs

import (
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
)

// A move gives the show a new row, and a new row used to read as a change that
// had just happened (CF-B43, review blocker 1). The new row keeps the time the
// old one's status was set: moving is not a new postponement.

// postponedFor stores a postponed show, then says its status was set ago ago.
func (e *noticeEnv) postponedFor(artist, day, id string, ago time.Duration, asOf time.Time) concerts.Concert {
	e.t.Helper()
	c := e.stored(artist, day, concerts.StatusPostponed, id, asOf)
	if _, err := e.pool.Exec(e.ctx, `UPDATE concerts SET status_changed_at = now() - $2::interval WHERE dedup_key = $1`,
		c.DedupKey, ago.String()); err != nil {
		e.t.Fatal(err)
	}
	return c
}

func TestMovingAShowThatWasAlreadyPostponedIsNotAChange(t *testing.T) {
	e := newNoticeEnv(t)
	// Postponed five days ago. One person saved it after that, one before but
	// switched alerts on only now; neither is owed a notice, by the rules for a
	// save made after the change and for a change older than 48 hours.
	after, before := e.user(userOpts{instant: true, push: true}), e.user(userOpts{instant: true, push: true})
	e.device(after, "tok-after")
	e.device(before, "tok-before")
	old := e.postponedFor("Stale", "2027-03-04", "STALE", 5*24*time.Hour, e.now.Add(-6*time.Hour))
	e.save(after, old, 24*time.Hour)
	e.save(before, old, 10*24*time.Hour)

	// The new day, stored as a scan would: status set now, as far as the database knows.
	e.stored("Stale", "2027-05-01", concerts.StatusPostponed, "STALE", e.now.Add(-time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 0 || len(e.apns.sent) != 0 {
		t.Errorf("a move announced an old postponement: %d emails, %d pushes", len(e.mail.msgs), len(e.apns.sent))
	}
	var saves int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_saved_concerts WHERE dedup_key = $1`,
		concerts.DedupKey("Stale", "2027-05-01", "The Room", "Portland")).Scan(&saves); err != nil || saves != 2 {
		t.Fatalf("setup: %d saves followed the move (%v), want 2", saves, err)
	}
}

// What the old row's savers are still owed they are still owed after the move,
// once.
func TestAChangeStillOwedIsSentOnceAfterTheShowMoves(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})
	old := e.postponedFor("Owed", "2027-03-04", "OWED", time.Hour, e.now.Add(-6*time.Hour))
	e.save(u, old, 24*time.Hour)
	e.stored("Owed", "2027-05-01", concerts.StatusPostponed, "OWED", e.now.Add(-time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	e.sweep()
	if len(e.mail.msgs) != 1 {
		t.Fatalf("%d emails, want the one notice owed, sent once", len(e.mail.msgs))
	}
}

// Rows stored before this release have no as_of. The first cancellation seen
// over one is shown but not announced; one seen after a listing that said normal
// is announced (CF-B43, review blocker 2).
func TestACancellationFirstSeenOverAnOldRowIsLabelledNotAnnounced(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})
	old := e.stored("Old Row", "2027-03-04", "", "OLDROW", time.Time{}) // no time: what the last release left
	known := e.stored("Known Row", "2027-03-04", "", "KNOWNROW", e.now.Add(-2*time.Hour))
	e.save(u, old, 24*time.Hour)
	e.save(u, known, 24*time.Hour)
	e.stored("Old Row", "2027-03-04", concerts.StatusCanceled, "OLDROW", e.now.Add(-time.Hour))
	e.stored("Known Row", "2027-03-04", concerts.StatusCanceled, "KNOWNROW", e.now.Add(-time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 1 || e.mail.msgs[0].Subject != "Canceled: Known Row on Thu, Mar 4" {
		t.Fatalf("emails = %+v, want one, for the show that was known normal", e.mail.msgs)
	}
	var status string
	if err := e.pool.QueryRow(e.ctx, `SELECT status FROM concerts WHERE dedup_key = $1`, old.DedupKey).Scan(&status); err != nil || status != concerts.StatusCanceled {
		t.Errorf("the old row's status = %q (%v), want canceled and labelled", status, err)
	}
}
