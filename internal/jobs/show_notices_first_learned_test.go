package jobs

import (
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
)

// A row and a listing both from before this release, then a cancellation: shown,
// not announced. Once a listing has said the show is on, the next cancellation is
// news and is sent (CF-B43, review blocker 2, through the real sweep).
func TestAnOldRowAndAnOldCachedListingThenCanceledIsNotAnnounced(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true, push: true})
	e.device(u, "tok")
	c := e.stored("Backlog", "2027-03-04", "", "BACKLOG", time.Time{})
	if _, err := e.pool.Exec(e.ctx, `UPDATE concerts SET tm_event_ids = '{}'`); err != nil { // as the last release wrote it
		t.Fatal(err)
	}
	e.save(u, c, 24*time.Hour)
	at := e.now
	e.stored("Backlog", "2027-03-04", "", "BACKLOG", time.Time{}) // the old cached listing: no time
	e.stored("Backlog", "2027-03-04", concerts.StatusCanceled, "BACKLOG", at.Add(-3*time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 0 || len(e.apns.sent) != 0 {
		t.Fatalf("a cancellation from before the release was announced: %d emails, %d pushes", len(e.mail.msgs), len(e.apns.sent))
	}
	e.stored("Backlog", "2027-03-04", "", "BACKLOG", at.Add(-2*time.Hour))
	e.stored("Backlog", "2027-03-04", concerts.StatusCanceled, "BACKLOG", at.Add(-time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 {
		t.Errorf("known to be on, then canceled: %d emails, %d pushes, want 1 each", len(e.mail.msgs), len(e.apns.sent))
	}
}

// The old day was postponed at a time nobody knows. Moving it while it is still
// postponed doesn't make that time now, for the person whose save moves or for
// one who had the new day saved already. A later cancellation is still news.
func TestMovingAShowPostponedAtAnUnknownTimeIsNotAChange(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})
	at := e.now
	old := e.stored("Unknown", "2027-03-04", "", "UNKNOWN", time.Time{})
	e.save(u, old, 24*time.Hour)
	e.stored("Unknown", "2027-03-04", concerts.StatusPostponed, "UNKNOWN", at.Add(-3*time.Hour))
	moved := e.stored("Unknown", "2027-05-01", concerts.StatusPostponed, "UNKNOWN", at.Add(-2*time.Hour))
	var changed *time.Time
	if err := e.pool.QueryRow(e.ctx, `SELECT c.status_changed_at FROM concerts c JOIN user_saved_concerts s USING (dedup_key) WHERE dedup_key = $1`, moved.DedupKey).Scan(&changed); err != nil {
		t.Fatalf("setup: the save did not follow: %v", err)
	}
	if changed != nil {
		t.Errorf("status_changed_at = %v on the new day, want unknown as on the old", changed)
	}
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 0 {
		t.Fatalf("%d emails for a move", len(e.mail.msgs))
	}
	e.stored("Unknown", "2027-05-01", concerts.StatusCanceled, "UNKNOWN", at.Add(-time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 1 || e.mail.msgs[0].Subject != "Canceled: Unknown on Sat, May 1" {
		t.Errorf("emails after the cancellation = %+v, want one", e.mail.msgs)
	}
}

// Only an earlier time is taken: a new day that was postponed first keeps its
// own, or the move would make its change look more recent than it was.
func TestAMoveNeverMakesAChangeLookNewer(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})
	at := e.now
	// The new day is stored with another ID beside it, so nothing moves yet.
	newDay := e.stored("Early", "2027-05-01", concerts.StatusPostponed, "OTHER", at.Add(-6*time.Hour))
	if _, err := e.pool.Exec(e.ctx, `UPDATE concerts SET status_changed_at = now() - interval '5 days'`); err != nil {
		t.Fatal(err)
	}
	e.save(u, newDay, 24*time.Hour) // after it was postponed
	e.stored("Early", "2027-03-04", concerts.StatusPostponed, "EARLY", at.Add(-3*time.Hour))
	e.stored("Early", "2027-05-01", concerts.StatusPostponed, "EARLY", at.Add(-2*time.Hour))
	var replaced int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM concerts WHERE superseded_by = $1`, newDay.DedupKey).Scan(&replaced); err != nil || replaced != 1 {
		t.Fatalf("setup: %d rows replaced (%v), want 1", replaced, err)
	}
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 0 {
		t.Errorf("%d emails about a postponement five days old", len(e.mail.msgs))
	}
}
