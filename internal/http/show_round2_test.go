package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/testdb"
)

// Retest of CF-B45a after fix round 1, against docs/specs/share-page.md.

// An act that dropped off a night that is still on is left out of the lineup, so
// nothing else on the page may present it as the show either.
func TestShowPageOfALiveShowIsNotNamedOrTimedAfterACanceledAct(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	gone := listed(actAt("gone act", showDay().Add(-time.Hour)), t0, []string{"e1"}, "Gone Act")
	gone.EventName, gone.Status = "Gone Act", concerts.StatusCanceled
	live := listed(actAt("alpha", showDay()), t0, []string{"e2"}, "Alpha")
	live.EventName = "Alpha"
	store(t, pool, gone, live)

	body := fetch(r, http.MethodGet, eventKeyOf(live)).Body.String()
	if got := ogTitle(t, body); got != "Alpha at Crystal Ballroom" {
		t.Errorf("og:title = %q, want %q", got, "Alpha at Crystal Ballroom")
	}
	if strings.Contains(body, "7:00 PM") {
		t.Error("the page gives the canceled act's time as Alpha's")
	}
}

// A title is dropped only when it equals a lineup name. One listing titled after
// its performer does not take another listing's real title with it.
func TestShowPageKeepsATitleBesideOneThatRepeatsAnAct(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	a := listed(actAt("alpha", showDay().Add(-time.Hour)), t0, []string{"e1"}, "Alpha")
	a.EventName = "Alpha"
	b := listed(actAt("beta", showDay()), t0, []string{"e2"}, "Alpha", "Beta")
	b.EventName = "Spring Fest"
	store(t, pool, a, b)
	if got := ogTitle(t, fetch(r, http.MethodGet, eventKeyOf(a)).Body.String()); got != "Spring Fest" {
		t.Errorf("og:title = %q, want the title that repeats no act", got)
	}
}

// Normalize empties a name made of punctuation ("!!!" is a real band). That name
// is not a duplicate of anything, so it stays on the bill.
func TestShowPageListsAnActWhoseNameIsAllPunctuation(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	c := listed(actAt("alpha", showDay()), t0, []string{"e1"}, "!!!", "Alpha", "Beta")
	store(t, pool, c)
	items := listItems(t, fetch(r, http.MethodGet, eventKeyOf(c)).Body.String())
	if strings.Join(items, "|") != "!!!|Alpha|Beta" {
		t.Errorf("bill = %q, want all three acts", items)
	}
}

// "Page Cache-Control: public, max-age=300; everything else no-store."
func TestShowPageRefusalForTooManyRequestsIsNoStore(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	h := &ShowHandler{Pool: pool, BaseURL: "https://concertfinder.test", AppStoreURL: AppStoreURL}
	r := chi.NewRouter()
	h.Mount(r, auth.NewIPRateLimit(0.001, 1).Middleware)
	var last *httptest.ResponseRecorder
	for i := 0; i < 2; i++ {
		last = fetch(r, http.MethodGet, strings.Repeat("ab", 32))
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429", last.Code)
	}
	if got := last.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("429 Cache-Control = %q, want no-store", got)
	}
}

// A database that cannot be read is a 503, not "this show isn't listed", and a
// malformed key is a 404 that never asks it.
func TestShowPageWhenTheDatabaseCannotBeRead(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	pool.Close()
	r, _ := showRouter(pool, nil)
	rec := fetch(r, http.MethodGet, strings.Repeat("ab", 32))
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("unreadable database answers %d %v", rec.Code, rec.Header())
	}
	if rec := fetch(r, http.MethodGet, "not-a-key"); rec.Code != http.StatusNotFound {
		t.Errorf("malformed key answers %d; it should not have queried", rec.Code)
	}
}

// Fix round 2: the status is worked out from every row, the rows the page may
// not use are then dropped, and the event is grouped once from what is left.

func linksOf(t *testing.T, body string) []string {
	t.Helper()
	var out []string
	for _, a := range elements(t, body, "a") {
		if h := attr(a, "href"); strings.HasPrefix(h, "https://") && !strings.Contains(h, "apps.apple.com") {
			out = append(out, h)
		}
	}
	return out
}

// A fallback-chain row names no lineup and its stored start can belong to an act
// the page does not name. With a one-name lineup the time is the lineup rows' own.
func TestShowPageTimeIgnoresARowWithNoLineup(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	tm := listed(actAt("alpha", showDay()), t0, []string{"e1"}, "Alpha")
	other := actAt("other act", showDay().Add(-time.Hour)) // 7 PM, no lineup
	other.Links = []concerts.TicketLink{{Source: concerts.SourceOfficial, URL: "https://other.example/tour"}}
	store(t, pool, tm, other)
	body := fetch(r, http.MethodGet, eventKeyOf(tm)).Body.String()
	if !strings.Contains(body, "8:00 PM") || strings.Contains(body, "7:00 PM") {
		t.Error("the time is the lineup-less row's, or missing")
	}
	// Nor does the page link to that row's site.
	for _, l := range linksOf(t, body) {
		if strings.Contains(l, "other.example") {
			t.Errorf("a link from a row with no lineup is shown: %s", l)
		}
	}
}

// With no lineup anywhere, every row is used.
func TestShowPageUsesRowsWithNoLineupWhenNoneHasOne(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	a := actAt("a", showDay())
	a.Links = []concerts.TicketLink{{Source: concerts.SourceOfficial, URL: "https://a.example/tour"}}
	store(t, pool, a)
	body := fetch(r, http.MethodGet, eventKeyOf(a)).Body.String()
	if len(linksOf(t, body)) == 0 {
		t.Error("no link shown for a show that has no lineup on any row")
	}
}

// A canceled row of a bill that is still on adds nothing: not its link, not its
// event name, not its time.
func TestShowPageOfALiveShowDropsACanceledRowsLink(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	gone := listed(actAt("gone", showDay().Add(-time.Hour)), t0, []string{"e1"}, "Gone Act")
	gone.Status = concerts.StatusCanceled
	gone.Links = []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/gone"}}
	live := listed(actAt("alpha", showDay()), t0, []string{"e2"}, "Alpha")
	live.Links = []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/live"}}
	store(t, pool, gone, live)
	body := fetch(r, http.MethodGet, eventKeyOf(live)).Body.String()
	if strings.Contains(body, "event/gone") || !strings.Contains(body, "event/live") {
		t.Errorf("links = %v", linksOf(t, body))
	}
	if strings.Contains(body, "Gone Act") {
		t.Error("a canceled act is named")
	}
}

// A show that is canceled as a whole keeps all its rows.
func TestShowPageOfACanceledShowKeepsEveryRow(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	a := listed(actAt("a", showDay()), t0, []string{"e1"}, "Alpha")
	b := listed(actAt("b", showDay().Add(time.Hour)), t0, []string{"e2"}, "Beta")
	a.Status, b.Status = concerts.StatusCanceled, concerts.StatusCanceled
	store(t, pool, a, b)
	body := fetch(r, http.MethodGet, eventKeyOf(a)).Body.String()
	if items := listItems(t, body); strings.Join(items, "|") != "Alpha|Beta" {
		t.Errorf("bill = %q", items)
	}
	if !strings.Contains(body, "Canceled") {
		t.Error("no label")
	}
}

// A title of "???" is not the lineup name "!!!": names Normalize empties are
// compared as written.
func TestShowPageTitleOfPunctuationIsNotAnAct(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	c := listed(actAt("x", showDay()), t0, []string{"e1"}, "!!!")
	c.EventName = "???"
	store(t, pool, c)
	if got := ogTitle(t, fetch(r, http.MethodGet, eventKeyOf(c)).Body.String()); got != "???" {
		t.Errorf("og:title = %q", got)
	}
	d := listed(actAt("y", showDay().AddDate(0, 0, 1)), t0, []string{"e2"}, "!!!")
	d.EventName = "!!!"
	store(t, pool, d)
	if got := ogTitle(t, fetch(r, http.MethodGet, eventKeyOf(d)).Body.String()); got != "!!! at Crystal Ballroom" {
		t.Errorf("og:title = %q, want the repeat of the act dropped", got)
	}
}

// The status comes from every row, even one the page then leaves out.
func TestShowPageLabelComesFromEveryRow(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	a := listed(actAt("a", showDay()), t0, []string{"e1"}, "Alpha")
	a.Status = concerts.StatusPostponed
	b := actAt("b", showDay()) // no lineup, on sale: the more alive
	store(t, pool, a, b)
	body := fetch(r, http.MethodGet, eventKeyOf(a)).Body.String()
	if strings.Contains(body, "Postponed") {
		t.Error("the label ignores a live row")
	}
}
