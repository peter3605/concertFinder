package concerts

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// When tickets go on sale (CF-B44, docs/specs/on-sale.md).

func saleAt(day, hour int) time.Time { return time.Date(2027, 1, day, hour, 0, 0, 0, time.UTC) }

// selling is listing(id, status, asOf) with sales: public start (zero = none),
// zone, and presales.
func selling(id, status string, asOf, public time.Time, zone string, pre ...ticketmaster.Presale) ticketmaster.Event {
	e := listing(id, status, asOf)
	e.PublicStart, e.Timezone, e.Presales = public, zone, pre
	return e
}

func presale(name string, day int) ticketmaster.Presale {
	return ticketmaster.Presale{Name: name, Start: saleAt(day, 10), End: saleAt(day, 22)}
}

// mergedInEveryOrder merges the listings in every order, flat and as two
// partial merges merged again, and requires one answer.
func mergedInEveryOrder(t *testing.T, evs ...ticketmaster.Event) *Sales {
	t.Helper()
	var want *Sales
	for n, perm := range permutations(len(evs)) {
		ordered := make([]Concert, len(perm))
		for i, p := range perm {
			ordered[i] = tmEventToConcert(evs[p], target)
		}
		flat := mergeAll(ordered...)
		if n == 0 {
			want = flat.Sales
		}
		if !reflect.DeepEqual(flat.Sales, want) {
			t.Fatalf("order %v: %+v, want %+v", perm, flat.Sales, want)
		}
		for cut := 1; cut < len(ordered); cut++ {
			nested := mergeAll(mergeAll(ordered[:cut]...), mergeAll(ordered[cut:]...))
			if !reflect.DeepEqual(nested.Sales, want) || nested.Status != flat.Status {
				t.Fatalf("order %v cut %d: merged merges give %+v, want %+v", perm, cut, nested.Sales, want)
			}
		}
	}
	return want
}

func TestMergeTakesTheEarliestPublicStart(t *testing.T) {
	got := mergedInEveryOrder(t,
		selling("a", "", t1, saleAt(9, 15), "America/New_York"),
		selling("b", "", t2, saleAt(8, 15), "America/Chicago"),
		selling("c", "", t1, time.Time{}, "America/Denver"),
	)
	if got == nil || !got.PublicStart.Equal(saleAt(8, 15)) || got.Timezone != "America/Chicago" || got.Presales != nil {
		t.Errorf("sales = %+v", got)
	}
}

func TestMergeKeepsTheNewestCopyOfOneEventsSales(t *testing.T) {
	for name, newer := range map[string]time.Time{"moved later": saleAt(12, 15), "moved earlier": saleAt(2, 15), "withdrawn": {}} {
		t.Run(name, func(t *testing.T) {
			got := mergedInEveryOrder(t,
				selling("a", "", t1, saleAt(9, 15), "America/New_York"),
				selling("a", "", t2, newer, "America/New_York"),
			)
			switch {
			case newer.IsZero():
				if got != nil {
					t.Errorf("sales = %+v, want none", got)
				}
			case got == nil || !got.PublicStart.Equal(newer):
				t.Errorf("sales = %+v, want %v", got, newer)
			}
		})
	}
	t.Run("two answers at one instant settle the same way in any order", func(t *testing.T) {
		mergedInEveryOrder(t,
			selling("a", "", t1, saleAt(9, 15), "America/New_York"),
			selling("a", "", t1, saleAt(8, 15), "America/New_York"),
			selling("a", "", t1, time.Time{}, ""),
		)
	})
}

func TestMergeLeavesCanceledListingsOutOfTheOnSale(t *testing.T) {
	got := mergedInEveryOrder(t,
		selling("package", StatusCanceled, t2, saleAt(1, 15), "America/Chicago", presale("Package", 1)),
		selling("live", "", t1, saleAt(9, 15), "America/New_York"),
	)
	if got == nil || !got.PublicStart.Equal(saleAt(9, 15)) || got.Timezone != "America/New_York" || got.Presales != nil {
		t.Errorf("beside a live listing: %+v", got)
	}
	got = mergedInEveryOrder(t,
		selling("x", StatusCanceled, t1, saleAt(9, 15), "America/New_York"),
		selling("y", StatusCanceled, t1, saleAt(8, 15), "America/New_York"),
	)
	if got == nil || !got.PublicStart.Equal(saleAt(8, 15)) {
		t.Errorf("all canceled: %+v", got)
	}
}

func TestMergeUnionsSortsAndCutsPresales(t *testing.T) {
	noStart := ticketmaster.Presale{Name: "No start", End: saleAt(3, 0)}
	got := mergedInEveryOrder(t,
		selling("a", "", t1, saleAt(9, 10), "America/New_York", presale("B", 7), presale("Artist", 6), noStart),
		selling("b", "", t1, time.Time{}, "America/New_York",
			presale("Artist", 6), presale("A", 7), presale("At public start", 9), presale("After", 11)),
	)
	var names []string
	for _, p := range got.Presales {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "Artist,A,B" {
		t.Errorf("presales = %v", names)
	}

	var many []ticketmaster.Presale
	for d := 14; d >= 1; d-- {
		many = append(many, presale(fmt.Sprintf("p%02d", d), d))
	}
	got = mergedInEveryOrder(t,
		selling("a", "", t1, time.Time{}, "America/Chicago", many[:7]...),
		selling("b", "", t1, time.Time{}, "America/Denver", many[7:]...),
	)
	if len(got.Presales) != 10 || got.Presales[0].Name != "p01" || got.Presales[9].Name != "p10" {
		t.Errorf("cut presales = %+v", got.Presales)
	}
	// With no public start the zone is the first presale's listing's.
	if !got.PublicStart.IsZero() || got.Timezone != "America/Denver" {
		t.Errorf("zone = %q, public = %v", got.Timezone, got.PublicStart)
	}
}

// Acts on one bill merge the same way onto the Event; the acts carry nothing.
func TestEventSalesMergeOverItsActs(t *testing.T) {
	act := func(name, status string, public time.Time, pre ...ticketmaster.Presale) Concert {
		return tmEventToConcert(selling("id-"+name, status, t1, public, "America/New_York", pre...), Target{ID: name, Name: name})
	}
	ev := GroupEvents([]Concert{
		act("A", "", saleAt(9, 15), presale("A presale", 7)),
		act("B", StatusCanceled, saleAt(1, 15)),
		act("C", "", saleAt(8, 15), presale("A presale", 7), presale("Late", 9)),
	})[0]
	if ev.Sales == nil || !ev.Sales.PublicStart.Equal(saleAt(8, 15)) || len(ev.Sales.Presales) != 1 {
		t.Errorf("event sales = %+v", ev.Sales)
	}
	acts, _ := json.Marshal(ev.Acts)
	if strings.Contains(string(acts), "sales") {
		t.Errorf("an act carries sales: %s", acts)
	}
	plain, _ := json.Marshal(GroupEvents([]Concert{act("D", "", time.Time{})})[0])
	if strings.Contains(string(plain), "sales") {
		t.Errorf("an event with nothing known carries a sales key: %s", plain)
	}
}

func TestDiscoverCarriesSales(t *testing.T) {
	e := selling("a", "", time.Time{}, saleAt(9, 15), "America/New_York", presale("Artist Presale", 8))
	e.Venue.Latitude, e.Venue.Longitude = 45.5, -122.6
	e.Lineup = []ticketmaster.Attraction{{ID: "K1", Name: "The Band"}}
	blob, _ := json.Marshal([]ticketmaster.Event{e})
	ev := GroupEvents(FromCachedTicketmaster([][]byte{blob}, saleAt(1, 0)))[0]
	if ev.Sales == nil || !ev.Sales.PublicStart.Equal(saleAt(9, 15)) || len(ev.Sales.Presales) != 1 {
		t.Errorf("discover sales = %+v", ev.Sales)
	}
}

func TestSalesAreNotPartOfTheKeys(t *testing.T) {
	plain := tmEventToConcert(listing("a", "", t1), target)
	sold := tmEventToConcert(selling("a", "", t1, saleAt(9, 15), "America/New_York", presale("P", 8)), target)
	if sold.Sales == nil || sold.DedupKey != plain.DedupKey {
		t.Errorf("sales %+v, DedupKey %s vs %s", sold.Sales, sold.DedupKey, plain.DedupKey)
	}
	a, b := GroupEvents([]Concert{plain})[0], GroupEvents([]Concert{sold})[0]
	if a.EventKey != b.EventKey {
		t.Errorf("EventKey %s vs %s", a.EventKey, b.EventKey)
	}
	if sold.DedupKey != DedupKey("The Band", "2027-03-04", "The Room", "Portland") {
		t.Error("DedupKey no longer matches its documented inputs")
	}
}

// A listing cached before the release has no sales: it says nothing about them
// and its status vote counts exactly as before.
func TestAListingCachedBeforeSalesIsUnknownAndVotesAsBefore(t *testing.T) {
	var old []ticketmaster.Event
	blob := `[{"ID":"old","Name":"Night","URL":"https://tm.example/show","Start":"2027-03-05T03:00:00Z",
		"LocalDate":"2027-03-04","Venue":{"Name":"The Room","City":"Portland","State":"OR"},"StatusKnown":true}]`
	if err := json.Unmarshal([]byte(blob), &old); err != nil {
		t.Fatal(err)
	}
	stampAsOf(old, t2)
	c := tmEventToConcert(old[0], target)
	if c.Sales != nil || !c.voted || c.Status != "" || !c.AsOf.Equal(t2) {
		t.Errorf("old listing: sales %+v voted %v status %q as_of %v", c.Sales, c.voted, c.Status, c.AsOf)
	}
	fresh := tmEventToConcert(selling("new", StatusCanceled, t1, saleAt(9, 15), "America/New_York"), target)
	got := mergeAll(fresh, c)
	if got.Status != "" { // the live old listing still outvotes the canceled one
		t.Errorf("status = %q", got.Status)
	}
	if got.Sales != nil { // and the canceled one does not set the time
		t.Errorf("sales = %+v", got.Sales)
	}
	got = mergeAll(c, tmEventToConcert(selling("new", "", t1, saleAt(9, 15), "America/New_York"), target))
	if got.Sales == nil || !got.Sales.PublicStart.Equal(saleAt(9, 15)) {
		t.Errorf("beside a fresh live listing: %+v", got.Sales)
	}
}

// onSale reads the column and the body's sales for one stored row.
func (e *movedEnv) onSale(c Concert) (*time.Time, *Sales) {
	e.t.Helper()
	var at *time.Time
	var body []byte
	if err := e.pool.QueryRow(e.ctx, `SELECT on_sale_at, data FROM concerts WHERE dedup_key = $1`, c.DedupKey).Scan(&at, &body); err != nil {
		e.t.Fatal(err)
	}
	var stored Concert
	if err := json.Unmarshal(body, &stored); err != nil {
		e.t.Fatal(err)
	}
	return at, stored.Sales
}

func TestStoredOnSaleFollowsTheNewestListing(t *testing.T) {
	e := newMovedEnv(t)
	at := func(asOf, public time.Time) Concert {
		return mergeAll(tmEventToConcert(selling("a", "", asOf, public, "America/New_York"), target))
	}
	check := func(step string, want time.Time) {
		t.Helper()
		col, sales := e.onSale(at(t0, time.Time{}))
		if want.IsZero() {
			if col != nil || sales != nil {
				t.Errorf("%s: column %v body %+v, want neither", step, col, sales)
			}
			return
		}
		if col == nil || sales == nil || !col.Equal(want) || !sales.PublicStart.Equal(want) {
			t.Errorf("%s: column %v body %+v, want %v", step, col, sales, want)
		}
	}
	e.store(at(t1, saleAt(9, 15)))
	check("stored", saleAt(9, 15))
	e.store(at(t2, saleAt(12, 15)))
	check("a newer answer moves it", saleAt(12, 15))
	e.store(at(t1, saleAt(2, 15)))
	check("an older one changes nothing", saleAt(12, 15))

	fallback := at(t3, saleAt(2, 15))
	fallback.EventIDs, fallback.Sales, fallback.AsOf, fallback.voted = nil, nil, time.Time{}, false
	row, err := RowOf(fallback)
	if err != nil || !row.NoListing {
		t.Fatalf("setup: %+v %v", row, err)
	}
	e.store(fallback)
	check("a fallback answer keeps both", saleAt(12, 15))

	e.store(at(t3, time.Time{}))
	check("a newer answer withdraws it", time.Time{})
	e.store(fallback)
	check("a fallback answer adds none", time.Time{})

	// A presale alone: the body carries it, the column stays null.
	only := mergeAll(tmEventToConcert(selling("a", "", t3.Add(time.Hour), time.Time{}, "America/New_York", presale("P", 5)), target))
	e.store(only)
	if col, sales := e.onSale(only); col != nil || sales == nil || len(sales.Presales) != 1 {
		t.Errorf("presale only: column %v body %+v", col, sales)
	}
}

func TestShowGenerationMovesWhenKnownSalesChange(t *testing.T) {
	e := newMovedEnv(t)
	at := func(asOf, public time.Time) Concert {
		return mergeAll(tmEventToConcert(selling("a", "", asOf, public, "America/New_York"), target))
	}
	e.store(at(t0, time.Time{}))
	for _, tc := range []struct {
		name  string
		c     Concert
		moves bool
	}{
		{"learned for the first time", at(t1, saleAt(9, 15)), false},
		{"the same again", at(t2, saleAt(9, 15)), false},
		{"an older answer the guard rejects", at(t1, saleAt(2, 15)), false},
		{"changed", at(t2.Add(time.Minute), saleAt(12, 15)), true},
		{"removed", at(t3, time.Time{}), true},
	} {
		before := db.ShowGeneration()
		e.store(tc.c)
		if moved := db.ShowGeneration() != before; moved != tc.moves {
			t.Errorf("%s: generation moved = %v, want %v", tc.name, moved, tc.moves)
		}
	}
}

// The feed groups rows read back from storage, in whatever order they come: the
// event's sales must not depend on it.
func TestEventSalesFromStoredRowsDoNotDependOnOrder(t *testing.T) {
	act := func(name, status string, public time.Time, zone string, pre ...ticketmaster.Presale) Concert {
		c := mergeAll(tmEventToConcert(selling("id-"+name, status, t1, public, zone, pre...), Target{ID: name, Name: name}))
		body, err := EncodeSharedRow(c)
		if err != nil {
			t.Fatal(err)
		}
		var back Concert
		if err := json.Unmarshal(body, &back); err != nil {
			t.Fatal(err)
		}
		return back
	}
	rows := []Concert{
		act("A", "", saleAt(9, 15), "America/New_York", presale("Early", 6), presale("Between", 8)),
		act("B", "", saleAt(8, 8), "America/Chicago", presale("Early", 6), presale("Second", 7)),
		act("C", StatusCanceled, saleAt(1, 15), "America/Denver", presale("Gone", 1)),
		act("D", StatusPostponed, time.Time{}, "America/Denver", presale("Other", 5)),
	}
	want := &Sales{PublicStart: saleAt(8, 8), Timezone: "America/Chicago", Presales: []Presale{
		{Name: "Other", Start: saleAt(5, 10), End: saleAt(5, 22)},
		{Name: "Early", Start: saleAt(6, 10), End: saleAt(6, 22)},
		{Name: "Second", Start: saleAt(7, 10), End: saleAt(7, 22)},
	}}
	for _, perm := range permutations(len(rows)) {
		ordered := make([]Concert, len(perm))
		for i, p := range perm {
			ordered[i] = rows[p]
		}
		evs := GroupEvents(ordered)
		if len(evs) != 1 {
			t.Fatalf("order %v: %d events", perm, len(evs))
		}
		if !reflect.DeepEqual(evs[0].Sales, want) {
			t.Fatalf("order %v: %+v, want %+v", perm, evs[0].Sales, want)
		}
	}
}

// A presale is part of what a cached feed shows: changing one with the public
// start unchanged counts, and a fallback answer neither loses it nor counts.
func TestAChangedPresaleMovesTheGenerationAndAFallbackDoesNot(t *testing.T) {
	e := newMovedEnv(t)
	at := func(asOf time.Time, pre ticketmaster.Presale) Concert {
		return mergeAll(tmEventToConcert(selling("a", "", asOf, saleAt(9, 15), "America/New_York", pre), target))
	}
	e.store(at(t1, presale("P", 5)))
	before := db.ShowGeneration()
	e.store(at(t2, presale("P", 6)))
	if db.ShowGeneration() == before {
		t.Error("a moved presale did not move the generation")
	}

	fallback := at(t3, presale("P", 7))
	fallback.EventIDs, fallback.Sales, fallback.AsOf, fallback.voted = nil, nil, time.Time{}, false
	before = db.ShowGeneration()
	e.store(fallback)
	if db.ShowGeneration() != before {
		t.Error("a fallback answer moved the generation")
	}
	col, sales := e.onSale(fallback)
	if col == nil || sales == nil || len(sales.Presales) != 1 || !sales.Presales[0].Start.Equal(saleAt(6, 10)) ||
		!sales.PublicStart.Equal(*col) || sales.Timezone != "America/New_York" {
		t.Errorf("after a fallback answer: column %v body %+v", col, sales)
	}
}
