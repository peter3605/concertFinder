package http

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/testdb"
)

// Retest of CF-B45a after fix round 2: rules of docs/specs/share-page.md that no
// other test reaches.

// "Rows taken by start, then dedup_key; duplicates dropped by Normalize; passed
// through dropCombinedLead", and a stored start decides the order, not a name.
func TestShowPageLineupOrderDuplicatesAndCombinedLead(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	early := listed(actAt("zz", showDay().Add(-time.Hour)), t0, []string{"e1"}, "Usher Raymond & Chris Brown", "USHER", "Chris Brown")
	late := listed(actAt("aa", showDay()), t0, []string{"e2"}, "Opener", "Usher", "The Closer", "Closer")
	store(t, pool, late, early)
	items := listItems(t, fetch(r, http.MethodGet, eventKeyOf(early)).Body.String())
	if got := strings.Join(items, "|"); got != "USHER|Chris Brown|Opener|The Closer" {
		t.Errorf("bill = %q", got)
	}

	// Same start: dedup_key decides, whatever order the rows were written in.
	x := listed(actAt("one", showDay().AddDate(0, 0, 1)), t0, []string{"e3"}, "From One")
	y := listed(actAt("two", showDay().AddDate(0, 0, 1)), t0, []string{"e4"}, "From Two")
	want := "From One|From Two"
	if y.DedupKey < x.DedupKey {
		want = "From Two|From One"
	}
	store(t, pool, y, x)
	if got := strings.Join(listItems(t, fetch(r, http.MethodGet, eventKeyOf(x)).Body.String()), "|"); got != want {
		t.Errorf("bill = %q, want %q", got, want)
	}
}

// Links by priority; a canceled show's are not buttons and are named by their
// source when there are several.
func TestShowPageLinkOrderAndCanceledLinkNames(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	links := []concerts.TicketLink{
		{Source: concerts.SourceSongkick, URL: "https://songkick.example/c"},
		{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/abc"},
		{Source: concerts.SourceOfficial, URL: "https://band.example/tour"},
	}
	on := listed(actAt("on", showDay()), t0, []string{"e1"}, "Alpha")
	off := listed(actAt("off", showDay().AddDate(0, 0, 1)), t0, []string{"e2"}, "Alpha")
	on.Links, off.Links = links, links
	off.Status = concerts.StatusCanceled
	store(t, pool, on, off)

	read := func(c concerts.Concert) (names []string, buttons int) {
		for _, a := range elements(t, fetch(r, http.MethodGet, eventKeyOf(c)).Body.String(), "a") {
			href := attr(a, "href")
			if href == AppStoreURL || strings.HasPrefix(href, "https://concertfinder.test/") {
				continue
			}
			names = append(names, text(a))
			if strings.Contains(attr(a, "class"), "button") {
				buttons++
			}
			if attr(a, "rel") != "noopener noreferrer" {
				t.Errorf("%s has rel %q", href, attr(a, "rel"))
			}
		}
		return names, buttons
	}
	if names, n := read(on); strings.Join(names, "|") != "Official site|Ticketmaster|Songkick" || n != 3 {
		t.Errorf("live show: %q, %d buttons", names, n)
	}
	if names, n := read(off); strings.Join(names, "|") != "Official site event page|Ticketmaster event page|Songkick event page" || n != 0 {
		t.Errorf("canceled show: %q, %d buttons", names, n)
	}
}

// The time is the earliest start among the rows the page uses, and is left out
// when that one is not on the venue's clock.
func TestShowPageTimeIsTheEarliestOnTheVenuesClock(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	late := listed(actAt("late", showDay()), t0, []string{"e1"}, "Alpha")
	early := listed(actAt("early", showDay().Add(-3*time.Hour)), t0, []string{"e2"}, "ALPHA")
	store(t, pool, late, early)
	if body := fetch(r, http.MethodGet, eventKeyOf(late)).Body.String(); !strings.Contains(body, "5:00 PM") || strings.Contains(body, "8:00 PM") {
		t.Error("the time is not the earliest start")
	}
	utc := listed(actAt("utc", showDay().AddDate(0, 0, 1)), t0, []string{"e3"}, "Alpha")
	utc.Date = utc.Date.UTC()
	store(t, pool, utc)
	body := fetch(r, http.MethodGet, eventKeyOf(utc)).Body.String()
	if strings.Contains(body, " AM") || strings.Contains(body, " PM") {
		t.Error("a UTC instant is shown as the venue's time")
	}
	if !strings.Contains(body, showDay().AddDate(0, 0, 1).Format("Monday, January 2, 2006")) {
		t.Error("the day is not the venue's")
	}
}

// A rescheduled show has its label, in the preview too, and keeps its button.
func TestShowPageRescheduledLabel(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	c := listed(actAt("alpha", showDay()), t0, []string{"e1"}, "Alpha")
	c.Status = concerts.StatusRescheduled
	store(t, pool, c)
	body := fetch(r, http.MethodGet, eventKeyOf(c)).Body.String()
	if !strings.Contains(body, `<span class="label">Rescheduled</span>`) || !strings.HasPrefix(metas(t, body)["og:description"], "Rescheduled · ") || !ticketButton(t, body) {
		t.Error("label, description or button missing")
	}
}
