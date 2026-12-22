package concerts

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// A Ticketmaster listing of one show: same artist, day, venue and city, so every
// listing below merges into one row.
func listing(id, status string, asOf time.Time) ticketmaster.Event {
	return ticketmaster.Event{
		ID: id, Name: "Night", URL: "https://tm.example/show",
		Start: time.Date(2027, 3, 5, 3, 0, 0, 0, time.UTC), LocalDate: "2027-03-04",
		Venue:  ticketmaster.Venue{Name: "The Room", City: "Portland", State: "OR"},
		Status: status, StatusKnown: true, AsOf: asOf,
	}
}

var target = Target{ID: "spotify-1", Name: "The Band"}

func mergeAll(cs ...Concert) Concert {
	m := NewMerger()
	for _, c := range cs {
		m.Add(c)
	}
	all := m.All()
	if len(all) != 1 {
		panic("listings did not merge into one show")
	}
	return all[0]
}

func permutations(n int) [][]int {
	if n == 1 {
		return [][]int{{0}}
	}
	var out [][]int
	for _, p := range permutations(n - 1) {
		for i := 0; i <= len(p); i++ {
			q := append(append(append([]int{}, p[:i]...), n-1), p[i:]...)
			out = append(out, q)
		}
	}
	return out
}

// Only Ticketmaster listings vote, the most alive wins, and the answer does not
// depend on the order the listings arrive in.
func TestMergeVotesMostAliveInEveryOrder(t *testing.T) {
	t1 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	fallback := Concert{Artist: ArtistRef{Name: "The Band"}, Date: time.Date(2027, 3, 5, 3, 0, 0, 0, time.UTC),
		LocalDate: "2027-03-04", Venue: "The Room", City: "Portland",
		Links: []TicketLink{{Source: SourceOfficial, URL: "https://band.example/show"}}}
	fallback.DedupKey = DedupKey("The Band", "2027-03-04", "The Room", "Portland")

	for _, tc := range []struct {
		name     string
		statuses []string // Ticketmaster listings
		fallback bool
		want     string
	}{
		{"canceled VIP package beside a live listing is a live show", []string{StatusCanceled, ""}, false, ""},
		{"rescheduled beats postponed beats canceled", []string{StatusCanceled, StatusPostponed, StatusRescheduled}, false, StatusRescheduled},
		{"postponed beats canceled", []string{StatusCanceled, StatusPostponed}, false, StatusPostponed},
		{"all canceled is canceled", []string{StatusCanceled, StatusCanceled}, false, StatusCanceled},
		{"normal beats everything", []string{StatusPostponed, "", StatusCanceled}, false, ""},
		{"a fallback listing does not vote against a canceled one", []string{StatusCanceled}, true, StatusCanceled},
		{"a fallback listing does not vote against a postponed one", []string{StatusPostponed, StatusCanceled}, true, StatusPostponed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var parts []Concert
			for i, st := range tc.statuses {
				parts = append(parts, tmEventToConcert(listing("ev"+string(rune('a'+i)), st, t1.Add(time.Duration(i)*time.Minute)), target))
			}
			if tc.fallback {
				parts = append(parts, fallback)
			}
			for _, perm := range permutations(len(parts)) {
				ordered := make([]Concert, len(parts))
				for i, p := range perm {
					ordered[i] = parts[p]
				}
				got := mergeAll(ordered...)
				if got.Status != tc.want {
					t.Fatalf("order %v: status = %q, want %q", perm, got.Status, tc.want)
				}
			}
		})
	}

	t.Run("a show only the fallback knows has no status", func(t *testing.T) {
		if got := mergeAll(fallback); got.Status != "" || !got.AsOf.IsZero() || len(got.EventIDs) != 0 {
			t.Errorf("fallback-only show carries %+v", got)
		}
	})
}

// as_of is the newest of the merged Ticketmaster listings, and the event IDs
// are all of theirs.
func TestMergeTakesNewestAsOfAndUnionsEventIDs(t *testing.T) {
	old := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	newer := old.Add(5 * time.Hour)
	got := mergeAll(
		tmEventToConcert(listing("b", "", old), target),
		tmEventToConcert(listing("a", StatusCanceled, newer), target),
	)
	if !got.AsOf.Equal(newer) {
		t.Errorf("AsOf = %v, want the newer %v", got.AsOf, newer)
	}
	if strings.Join(got.EventIDs, ",") != "a,b" {
		t.Errorf("EventIDs = %v, want [a b]", got.EventIDs)
	}
}

// Status never enters the key, and as_of and event IDs never leave the server.
func TestStatusIsNotPartOfTheKeysOrTheBody(t *testing.T) {
	asOf := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	normal := tmEventToConcert(listing("TMID9X", "", asOf), target)
	canceled := tmEventToConcert(listing("TMID9X", StatusCanceled, asOf), target)
	if normal.DedupKey != canceled.DedupKey {
		t.Errorf("DedupKey moved with status: %s vs %s", normal.DedupKey, canceled.DedupKey)
	}
	if normal.DedupKey != DedupKey("The Band", "2027-03-04", "The Room", "Portland") {
		t.Errorf("DedupKey no longer matches its documented inputs")
	}
	ek := func(c Concert) string { return EventKey(c.LocalDay(), c.Venue, c.City) }
	if ek(normal) != ek(canceled) {
		t.Errorf("EventKey moved with status")
	}
	if got := GroupEvents([]Concert{canceled})[0].EventKey; got != ek(normal) {
		t.Errorf("grouped EventKey = %s, want %s", got, ek(normal))
	}

	for name, c := range map[string]Concert{"normal": normal, "canceled": canceled} {
		body, err := EncodeSharedRow(c)
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{"as_of", "AsOf", "event_id", "EventID", "tm_event", "TMID9X"} {
			if strings.Contains(string(body), banned) {
				t.Errorf("%s row body contains %q: %s", name, banned, body)
			}
		}
	}
	body, _ := EncodeSharedRow(normal)
	if strings.Contains(string(body), "status") {
		t.Errorf("a normal show's row mentions status: %s", body)
	}
	body, _ = EncodeSharedRow(canceled)
	if !strings.Contains(string(body), `"status":"canceled"`) {
		t.Errorf("a canceled show's row does not carry its status: %s", body)
	}
	ev, _ := json.Marshal(GroupEvents([]Concert{canceled}))
	for _, banned := range []string{"as_of", "AsOf", "TMID9X", "tm_event"} {
		if strings.Contains(string(ev), banned) {
			t.Errorf("event JSON contains %q: %s", banned, ev)
		}
	}
}

func actConcert(name, status, movedFrom string) Concert {
	c := Concert{Artist: ArtistRef{Name: name}, Date: time.Date(2027, 3, 5, 3, 0, 0, 0, time.UTC),
		LocalDate: "2027-03-04", Venue: "The Room", City: "Portland", Status: status, RescheduledFrom: movedFrom}
	c.DedupKey = DedupKey(name, "2027-03-04", "The Room", "Portland")
	return c
}

// An act carries its own row's status; the event carries one only when every
// act does (the most alive of them), so one canceled show in a building does
// not cancel another there that night.
func TestEventAndActStatus(t *testing.T) {
	mixed := GroupEvents([]Concert{actConcert("A", StatusCanceled, ""), actConcert("B", "", "")})[0]
	if mixed.Status != "" {
		t.Errorf("a bill with one live act reads %q, want none", mixed.Status)
	}
	if mixed.Acts[0].Status != StatusCanceled || mixed.Acts[1].Status != "" {
		t.Errorf("act statuses = %q, %q", mixed.Acts[0].Status, mixed.Acts[1].Status)
	}
	allGone := GroupEvents([]Concert{actConcert("A", StatusCanceled, ""), actConcert("B", StatusCanceled, "")})[0]
	if allGone.Status != StatusCanceled {
		t.Errorf("a bill with every act canceled reads %q", allGone.Status)
	}
	ladder := GroupEvents([]Concert{actConcert("A", StatusCanceled, ""), actConcert("B", StatusPostponed, "")})[0]
	if ladder.Status != StatusPostponed {
		t.Errorf("canceled and postponed acts read %q, want postponed", ladder.Status)
	}
	moved := GroupEvents([]Concert{actConcert("A", StatusRescheduled, "2027-03-01"), actConcert("B", StatusRescheduled, "2027-03-01")})[0]
	if moved.RescheduledFrom != "2027-03-01" {
		t.Errorf("event rescheduled_from = %q", moved.RescheduledFrom)
	}
	half := GroupEvents([]Concert{actConcert("A", StatusRescheduled, "2027-03-01"), actConcert("B", StatusRescheduled, "")})[0]
	if half.RescheduledFrom != "" {
		t.Errorf("event rescheduled_from = %q when only one act moved", half.RescheduledFrom)
	}
	if body, _ := json.Marshal(GroupEvents([]Concert{actConcert("A", "", "")})[0]); strings.Contains(string(body), "status") || strings.Contains(string(body), "rescheduled") {
		t.Errorf("a normal event mentions a status: %s", body)
	}
}

// The discover view leaves canceled shows out and labels the rest.
func TestDiscoverLeavesOutCanceledShows(t *testing.T) {
	mk := func(id, status string) ticketmaster.Event {
		e := listing(id, status, time.Time{})
		e.Venue.Latitude, e.Venue.Longitude = 45.5, -122.6
		e.Lineup = []ticketmaster.Attraction{{ID: "att-" + id, Name: "Band " + id}}
		return e
	}
	blob, err := json.Marshal([]ticketmaster.Event{mk("c", StatusCanceled), mk("p", StatusPostponed), mk("n", "")})
	if err != nil {
		t.Fatal(err)
	}
	got := FromCachedTicketmaster([][]byte{blob}, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	byName := map[string]Concert{}
	for _, c := range got {
		byName[c.Artist.Name] = c
	}
	if _, ok := byName["Band c"]; ok {
		t.Error("a canceled show is in discover")
	}
	if byName["Band p"].Status != StatusPostponed {
		t.Errorf("postponed show status = %q", byName["Band p"].Status)
	}
	if c, ok := byName["Band n"]; !ok || c.Status != "" {
		t.Errorf("normal show = %+v, %v", c, ok)
	}
}
