package http

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
	"github.com/peterho/concertfinder/internal/testdb"
)

// The feed and the saved list say when a show is canceled, postponed or
// rescheduled, through the real handlers over the real tables (CF-B43). The
// moved show goes through the real scan persistence, so its saves follow.

type statusEvent struct {
	Venue           string `json:"venue"`
	Status          string `json:"status"`
	RescheduledFrom string `json:"rescheduled_from"`
	LocalDate       string `json:"local_date"`
	Acts            []struct {
		Artist          struct{ Name string } `json:"artist"`
		Status          string                `json:"status"`
		RescheduledFrom string                `json:"rescheduled_from"`
	} `json:"acts"`
}

func decodeEvents(t *testing.T, body []byte) map[string]statusEvent {
	t.Helper()
	var resp struct {
		Events []statusEvent `json:"events"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	out := map[string]statusEvent{}
	for _, e := range resp.Events {
		out[e.Venue] = e
	}
	return out
}

func TestFeedAndSavedListCarryStatusAndNothingInternal(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	v := &viewer{label: "status", artistID: "spotify-status", spotify: true}
	v.userID, v.token = newFeedUser(t, pool, v)
	if err := db.UpsertUserLocation(ctx, pool, db.UserLocation{UserID: v.userID, Latitude: loc.Latitude, Longitude: loc.Longitude, RadiusMiles: loc.RadiusMiles}); err != nil {
		t.Fatal(err)
	}

	start := time.Now().Add(20 * 24 * time.Hour).UTC().Truncate(time.Hour)
	day := start.Format("2006-01-02")
	asOf := time.Now().Add(-time.Hour)
	mk := func(venue, status string, id string) concerts.Concert {
		c := concerts.Concert{
			Artist: concerts.ArtistRef{ID: v.artistID, Name: "Act at " + venue},
			Date:   start, LocalDate: day, Venue: venue, City: "Washington", State: "DC",
			Latitude: loc.Latitude, Longitude: loc.Longitude, Status: status, AsOf: asOf,
			Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://tm.example/" + venue}},
		}
		if id != "" {
			c.EventIDs = []string{id}
		}
		c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
		return c
	}
	canceled, postponed, normal := mk("Cancel Hall", concerts.StatusCanceled, "SECRETID1"), mk("Later Hall", concerts.StatusPostponed, "SECRETID2"), mk("Normal Hall", "", "SECRETID3")
	if err := jobs.PersistScanResults(ctx, pool, v.userID, loc, jobs.FallbackLocation(loc), false, []concerts.Concert{canceled, postponed, normal}, true, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []concerts.Concert{canceled, postponed} {
		if ok, err := db.SaveConcert(ctx, pool, v.userID, c.DedupKey, 100); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}

	r := feedRouter(pool, loc)
	for _, path := range []string{"/me/concerts", "/me/saved-concerts"} {
		rec := request(t, r, "GET", path, v.token)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, banned := range []string{"as_of", "AsOf", "SECRETID", "tm_event", "superseded"} {
			if strings.Contains(body, banned) {
				t.Errorf("%s leaks %q: %s", path, banned, body)
			}
		}
		evs := decodeEvents(t, rec.Body.Bytes())
		if got := evs["Cancel Hall"]; got.Status != "canceled" || got.Acts[0].Status != "canceled" {
			t.Errorf("%s canceled event = %+v", path, got)
		}
		if got := evs["Later Hall"]; got.Status != "postponed" || got.Acts[0].Status != "postponed" {
			t.Errorf("%s postponed event = %+v", path, got)
		}
		if path == "/me/concerts" {
			// Absent when normal: not "", not null.
			var raw struct {
				Events []map[string]json.RawMessage `json:"events"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &raw)
			for _, e := range raw.Events {
				if strings.Contains(string(e["venue"]), "Normal") {
					if _, ok := e["status"]; ok {
						t.Errorf("a normal event carries a status key: %v", e)
					}
					var acts []map[string]json.RawMessage
					_ = json.Unmarshal(e["acts"], &acts)
					if _, ok := acts[0]["status"]; ok {
						t.Error("a normal act carries a status key")
					}
				}
			}
			if _, ok := evs["Normal Hall"]; !ok {
				t.Error("the normal show is missing from the feed")
			}
		}
	}
}

func TestSavedListFollowsAMovedShowAndSaysSo(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	mover := &viewer{label: "mover", artistID: "spotify-mover", spotify: true}
	mover.userID, mover.token = newFeedUser(t, pool, mover)
	other := &viewer{label: "other", artistID: "spotify-other", spotify: true}
	other.userID, other.token = newFeedUser(t, pool, other)

	oldStart := time.Now().Add(20 * 24 * time.Hour).UTC().Truncate(time.Hour)
	newStart := oldStart.Add(14 * 24 * time.Hour)
	show := func(start time.Time, asOf time.Time) concerts.Concert {
		c := concerts.Concert{
			Artist: concerts.ArtistRef{ID: "spotify-mover", Name: "Mover"}, Date: start, LocalDate: start.Format("2006-01-02"),
			Venue: "Move Hall", City: "Washington", State: "DC", Latitude: loc.Latitude, Longitude: loc.Longitude,
			EventIDs: []string{"MOVEID"}, AsOf: asOf,
			Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://tm.example/m"}},
		}
		c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
		return c
	}
	before := show(oldStart, time.Now().Add(-2*time.Hour))
	after := show(newStart, time.Now().Add(-time.Hour))
	if err := jobs.PersistScanResults(ctx, pool, mover.userID, loc, jobs.FallbackLocation(loc), false, []concerts.Concert{before}, true, nil); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.SaveConcert(ctx, pool, mover.userID, before.DedupKey, 100); err != nil || !ok {
		t.Fatal(ok, err)
	}
	// The other person's feed holds the old date, unsaved.
	if err := jobs.PersistScanResults(ctx, pool, other.userID, loc, jobs.FallbackLocation(loc), false, []concerts.Concert{before}, true, nil); err != nil {
		t.Fatal(err)
	}

	// A scan finds Ticketmaster's new date for the same event.
	if err := jobs.PersistScanResults(ctx, pool, mover.userID, loc, jobs.FallbackLocation(loc), false, []concerts.Concert{after}, true, nil); err != nil {
		t.Fatal(err)
	}

	r := feedRouter(pool, loc)
	rec := request(t, r, "GET", "/me/saved-concerts", mover.token)
	evs := decodeEvents(t, rec.Body.Bytes())
	got, ok := evs["Move Hall"]
	if !ok || len(evs) != 1 {
		t.Fatalf("saved list = %s", rec.Body.String())
	}
	if got.LocalDate != newStart.Format("2006-01-02") {
		t.Errorf("saved show is on %s, want the new date %s", got.LocalDate, newStart.Format("2006-01-02"))
	}
	if got.RescheduledFrom != oldStart.Format("2006-01-02") || got.Acts[0].RescheduledFrom != got.RescheduledFrom {
		t.Errorf("rescheduled_from = %q / %q, want %s", got.RescheduledFrom, got.Acts[0].RescheduledFrom, oldStart.Format("2006-01-02"))
	}
	if got.Status != "rescheduled" || got.Acts[0].Status != "rescheduled" {
		t.Errorf("a moved show with no status of its own reads %q", got.Status)
	}

	// The other person's feed no longer lists the replaced date, and says
	// nothing of "rescheduled_from": that is their save's, and they have none.
	rec = request(t, r, "GET", "/me/concerts", other.token)
	if strings.Contains(rec.Body.String(), oldStart.Format("2006-01-02")) {
		t.Errorf("the replaced row is still in another person's feed: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "rescheduled_from") {
		t.Errorf("rescheduled_from reached a person who never saved it: %s", rec.Body.String())
	}
	_ = uuid.Nil
}
