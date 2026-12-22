package http

import (
	"context"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
)

// CF-B42 beside CF-B43, with the status arriving as Ticketmaster sends it: the
// real scan decodes it, stores it and hands it to the alert step.
func TestCanceledListingIsAnnouncedOnlyWhenItReturns(t *testing.T) {
	e := newCoverageEnv(t, nil)
	e.pick("K8vGEESE", time.Hour)
	e.bell("K8vGEESE")
	e.scan() // baseline, nothing listed

	s := e.show("Geese", 20)
	s.status = "canceled"
	e.stub.set(func() { e.stub.shows = map[string][]tmShow{"K8vGEESE": {s}} })
	e.scan()
	if n := e.jobs(); n != 0 {
		t.Fatalf("a canceled listing queued %d jobs", n)
	}
	if n := e.n(`SELECT count(*) FROM concerts WHERE status = 'canceled' AND $1::uuid IS NOT NULL`); n != 1 {
		t.Fatalf("%d canceled rows stored, want 1: the status never reached the scan", n)
	}
	s.status = "onsale"
	e.stub.set(func() { e.stub.shows = map[string][]tmShow{"K8vGEESE": {s}} })
	e.scan()
	if n := e.jobs(); n != 2 {
		t.Fatalf("jobs when it returned = %d, want an email and a push", n)
	}
}

// CF-B42 beside CF-B47: an extra city's own scan, through the real worker. Its
// first complete scan announces nothing and leaves home's baseline alone.
func TestExtraCityScanAnnouncesNothingFirst(t *testing.T) {
	ctx := context.Background()
	e := newCoverageEnv(t, nil)
	e.pick("K8vGEESE", time.Hour)
	e.bell("K8vGEESE")
	e.scan() // home

	city := db.UserCity{UserID: e.userID, Latitude: 40.7128, Longitude: -74.006, RadiusMiles: 50, Label: "New York"}
	city, err := db.AddUserCity(ctx, e.pool, city, jobs.LocationKey(jobs.CityLocation(city)), 10)
	if err != nil {
		t.Fatal(err)
	}
	e.loc = jobs.CityLocation(city)
	there := e.show("Geese", 20)
	e.stub.set(func() { e.stub.shows = map[string][]tmShow{"K8vGEESE": {there}} })
	e.scan()
	if n := e.jobs(); n != 0 {
		t.Fatalf("the city's first scan queued %d jobs", n)
	}
	if n := e.baselines(); n != 2 {
		t.Fatalf("baselines = %d, want one for home and one for the city", n)
	}
	e.stub.set(func() { e.stub.shows["K8vGEESE"] = []tmShow{there, e.show("Geese", 25)} })
	e.scan()
	if n := e.jobs(); n != 2 {
		t.Fatalf("jobs for the city's next show = %d, want 2", n)
	}
}
