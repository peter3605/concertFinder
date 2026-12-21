package jobs

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
)

// Notices and moved shows (CF-B43, tester). A move gives the show a new
// dedup_key, which is half of the notice ledger's key.

// stored puts one listing through the real upsert and move step.
func (e *noticeEnv) stored(artist, day, status, id string, asOf time.Time) concerts.Concert {
	e.t.Helper()
	c := concerts.Concert{
		Artist: concerts.ArtistRef{Name: artist}, Date: e.now.Add(30 * 24 * time.Hour), LocalDate: day,
		Venue: "The Room", City: "Portland", State: "OR", Status: status, AsOf: asOf, EventIDs: []string{id},
		Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://tm.example/event-page"}},
	}
	c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	row, err := concerts.RowOf(c, e.now)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := (poolStore{pool: e.pool}).UpsertConcerts(e.ctx, []db.ConcertRow{row}); err != nil {
		e.t.Fatal(err)
	}
	return c
}

// A postponed show whose listing gets another day while it stays postponed is
// the same change to the person who saved it: they have been told.
func TestAMovedShowWithTheSameStatusIsNotAnnouncedTwice(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true, push: true})
	e.device(u, "tok")
	bystander := e.user(userOpts{instant: true, push: true})
	e.device(bystander, "tok-bystander")

	first := e.stored("Limbo", "2027-03-04", "", "LIMBO", e.now.Add(-3*time.Hour))
	e.save(u, first, 24*time.Hour)
	e.stored("Limbo", "2027-03-04", concerts.StatusPostponed, "LIMBO", e.now.Add(-2*time.Hour))
	e.now = time.Now().Add(time.Second) // status_changed_at is the database's clock
	e.sweep()
	if len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 {
		t.Fatalf("first change: %d emails, %d pushes, want 1 each", len(e.mail.msgs), len(e.apns.sent))
	}

	e.stored("Limbo", "2027-12-31", concerts.StatusPostponed, "LIMBO", e.now.Add(-time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 {
		t.Errorf("still postponed, on another day: %d emails, %d pushes in all, want 1 each", len(e.mail.msgs), len(e.apns.sent))
	}
	for _, m := range e.mail.msgs {
		if m.To != "n-"+u.String()+"@example.test" {
			t.Errorf("mailed %s, who saved nothing", m.To)
		}
	}
}

// A person who saved the old day is told when the new one is canceled, and the
// person who switched the channel off after the sweep queued is not.
func TestNoticeFollowsAMovedSaveAndRespectsALateOptOut(t *testing.T) {
	e := newNoticeEnv(t)
	u, quits := e.user(userOpts{instant: true}), e.user(userOpts{instant: true})
	first := e.stored("Mover", "2027-03-04", "", "MOVER", e.now.Add(-3*time.Hour))
	e.save(u, first, 24*time.Hour)
	e.save(quits, first, 24*time.Hour)
	e.stored("Mover", "2027-03-20", "", "MOVER", e.now.Add(-2*time.Hour))
	e.stored("Mover", "2027-03-20", concerts.StatusCanceled, "MOVER", e.now.Add(-time.Hour))
	e.now = time.Now().Add(time.Second)

	// Queued while on, off by the time it runs.
	if _, err := e.pool.Exec(e.ctx, `UPDATE users SET instant_notify_opt_in = false WHERE id = $1`, quits); err != nil {
		t.Fatal(err)
	}
	_, q := e.sweeper()
	for _, id := range []uuid.UUID{u, quits} {
		if _, err := q.Insert(e.ctx, SendShowNoticeArgs{UserID: id, Channel: "email"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.mail.msgs) != 1 || e.mail.msgs[0].To != "n-"+u.String()+"@example.test" {
		t.Fatalf("emails = %+v, want one, to the person still opted in", e.mail.msgs)
	}
	if e.mail.msgs[0].Subject != "Canceled: Mover on Sat, Mar 20" {
		t.Errorf("subject = %q, want the new day", e.mail.msgs[0].Subject)
	}
}
