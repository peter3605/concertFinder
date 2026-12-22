package email

import (
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
)

// The hour the clocks go back happens twice in New York on 2027-11-07; the
// short name tells the two apart (CF-B44b).
func TestOnSaleTimeInTheHourAClockChanges(t *testing.T) {
	for at, want := range map[time.Time]string{
		time.Date(2027, 11, 7, 5, 30, 0, 0, time.UTC): "Sun, Nov 7, 1:30 AM EDT",
		time.Date(2027, 11, 7, 6, 30, 0, 0, time.UTC): "Sun, Nov 7, 1:30 AM EST",
		time.Date(2027, 3, 14, 7, 0, 0, 0, time.UTC):  "Sun, Mar 14, 3:00 AM EDT",
	} {
		e := concerts.GroupEvents([]concerts.Concert{onSaleShow("A", "2027-12-01", at, "America/New_York")})[0]
		if got := OnSaleTime(e); got != want {
			t.Errorf("%s: %q, want %q", at, got, want)
		}
	}
}
