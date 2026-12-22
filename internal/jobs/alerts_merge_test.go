package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
)

// CF-B42 beside show status (CF-B43) and extra cities (CF-B47), through the
// worker's real alert step (docs/specs/pick-alerts.md, "Scan").

func canceled(c concerts.Concert) concerts.Concert {
	c.Status = concerts.StatusCanceled
	return c
}

func TestAlertCanceledShowIsAnnouncedWhenItReturns(t *testing.T) {
	e := newAlertEnv(t, true, true)
	e.bell("A")
	e.scan(alertLoc, nil, true, "tm:A") // baseline
	s := show("A", future(1))
	for range 2 { // neither announced nor noted, however often it is found
		f := e.scan(alertLoc, []concerts.Concert{canceled(s)}, true, "tm:A")
		wantJobs(t, "email while canceled", f.email)
		wantJobs(t, "push while canceled", f.push)
	}
	f := e.scan(alertLoc, []concerts.Concert{s}, true, "tm:A")
	wantJobs(t, "email on return", f.email, s.DedupKey)
	wantJobs(t, "push on return", f.push, s.DedupKey)
}

func TestAlertCanceledShowSeenBeforeTheBaselineIsNotAnnouncedOnReturn(t *testing.T) {
	e := newAlertEnv(t, true, true)
	e.bell("A")
	s := show("A", future(1))
	f := e.scan(alertLoc, []concerts.Concert{canceled(s)}, true, "tm:A") // notes and baselines
	wantJobs(t, "email from the first scan", f.email)
	wantJobs(t, "push from the first scan", f.push)
	f = e.scan(alertLoc, []concerts.Concert{s}, true, "tm:A")
	wantJobs(t, "email on return", f.email)
	wantJobs(t, "push on return", f.push)
}

func TestAlertCanceledShowOnAChannelThatIsOffIsNoted(t *testing.T) {
	e := newAlertEnv(t, true, false)
	e.bell("A")
	e.scan(alertLoc, nil, true, "tm:A")
	s := show("A", future(1))
	e.scan(alertLoc, []concerts.Concert{canceled(s)}, true, "tm:A")
	e.setOptIns(true, true)
	f := e.scan(alertLoc, []concerts.Concert{s}, true, "tm:A")
	wantJobs(t, "email, on all along", f.email, s.DedupKey)
	wantJobs(t, "push, switched on since", f.push)
}

func TestAlertNewExtraCityAnnouncesOnlyWhatAppearsAfterItsFirstScan(t *testing.T) {
	ctx := context.Background()
	e := newAlertEnv(t, true, true)
	e.pick("A", time.Hour)
	home := show("A", future(1))
	e.store(alertLoc, []concerts.Concert{home}, true, time.Now())
	e.bell("A") // baselined at home only

	city := db.UserCity{UserID: e.user.ID, Latitude: 40.7128, Longitude: -74.006, RadiusMiles: 50, Label: "New York"}
	city, err := db.AddUserCity(ctx, e.pool, city, LocationKey(CityLocation(city)), 10)
	if err != nil {
		t.Fatal(err)
	}
	loc := CityLocation(city)

	there := show("A", future(2))
	f := e.scan(loc, []concerts.Concert{there}, true, "tm:A")
	wantJobs(t, "email from the city's first scan", f.email)
	wantJobs(t, "push from the city's first scan", f.push)
	next := show("A", future(3))
	f = e.scan(loc, []concerts.Concert{there, next}, true, "tm:A")
	wantJobs(t, "email for the city's next show", f.email, next.DedupKey)
	wantJobs(t, "push for the city's next show", f.push, next.DedupKey)
}
