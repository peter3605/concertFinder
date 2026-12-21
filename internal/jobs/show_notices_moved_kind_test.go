package jobs

import (
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
)

// The other direction of a move (CF-B43): a notice carries to the new day only
// for the kind the new row is in. Normal on the new day, then postponed there,
// is a new change and gets its own notice.
func TestAMovedShowThatIsNormalAgainIsAnnouncedWhenItIsPostponedAgain(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})

	first := e.stored("Boomerang", "2027-03-04", "", "BOOM", e.now.Add(-4*time.Hour))
	e.save(u, first, 24*time.Hour)
	e.stored("Boomerang", "2027-03-04", concerts.StatusPostponed, "BOOM", e.now.Add(-3*time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 1 {
		t.Fatalf("first change: %d emails, want 1", len(e.mail.msgs))
	}

	// New date, listed as normal: nothing owed.
	e.stored("Boomerang", "2027-12-31", "", "BOOM", e.now.Add(-2*time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 1 {
		t.Fatalf("normal on the new day: %d emails in all, want 1", len(e.mail.msgs))
	}

	// Postponed again, on the new day: one more.
	e.stored("Boomerang", "2027-12-31", concerts.StatusPostponed, "BOOM", e.now.Add(-time.Hour))
	e.now = time.Now().Add(time.Second)
	e.sweep()
	if len(e.mail.msgs) != 2 {
		t.Errorf("postponed again on the new day: %d emails in all, want 2", len(e.mail.msgs))
	}
}
