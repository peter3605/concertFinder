package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/testdb"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// The rest of the share page's contract (CF-B45a fix round 1,
// docs/specs/share-page.md): where names come from, which of a bill's rows to
// believe, and what the page says when it cannot find out.

func listItems(t *testing.T, body string) []string {
	t.Helper()
	var out []string
	for _, li := range elements(t, body, "li") {
		out = append(out, strings.TrimSpace(text(li)))
	}
	return out
}

// ticketButton reports whether a ticket link is rendered as a button, which a
// canceled show never has (the app's own button shares the class).
func ticketButton(t *testing.T, body string) bool {
	t.Helper()
	for _, a := range elements(t, body, "a") {
		if strings.Contains(attr(a, "href"), "ticketmaster.com") && strings.Contains(attr(a, "class"), "button") {
			return true
		}
	}
	return false
}

func ogTitle(t *testing.T, body string) string { return metas(t, body)["og:title"] }

// Rows of one bill come from different scans. B's follower has not been scanned
// since A's learned the show was canceled, and "most alive wins" would let B's
// older "on sale" row outvote it.
func TestShowPageIgnoresAnOlderRowBesideANewerCanceledOne(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	day := showDay()
	newer := t0.Add(time.Hour)

	a := listed(actAt("a", day), newer, []string{"e1"}, "Alpha", "Beta")
	a.Status = concerts.StatusCanceled
	b := listed(actAt("b", day), t0, []string{"e1"}, "Alpha", "Beta")
	store(t, pool, a, b)
	body := fetch(r, http.MethodGet, eventKeyOf(a)).Body.String()
	if !strings.Contains(body, `<span class="label">Canceled</span>`) {
		t.Error("an older row outvoted the newer canceled one")
	}
	if ticketButton(t, body) {
		t.Error("the page sells tickets to a canceled show")
	}

	// The other way round: the newer answer is the live one, and the older
	// canceled row is the stale one.
	pool2 := testdb.Isolated(t, "../../migrations")
	r2, _ := showRouter(pool2, nil)
	a2 := listed(actAt("a", day), newer, []string{"e1"}, "Alpha", "Beta")
	b2 := listed(actAt("b", day), t0, []string{"e1"}, "Alpha", "Beta")
	b2.Status = concerts.StatusCanceled
	store(t, pool2, a2, b2)
	body = fetch(r2, http.MethodGet, eventKeyOf(a2)).Body.String()
	if strings.Contains(body, "Canceled") || !ticketButton(t, body) {
		t.Error("a stale canceled row cancelled a show a newer answer says is on")
	}
}

// A row is stale only when every one of its event IDs has a newer answer
// elsewhere, and a row without IDs never is.
func TestShowPageKeepsARowNotWhollyOvertaken(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	day := showDay()
	a := listed(actAt("a", day), t0.Add(time.Hour), []string{"e1"}, "Alpha")
	a.Status = concerts.StatusCanceled
	b := listed(actAt("b", day), t0, []string{"e1", "e2"}, "Alpha") // e2 is nobody else's
	store(t, pool, a, b)
	rec := fetch(r, http.MethodGet, eventKeyOf(a))
	body := rec.Body.String()
	if rec.Code != 200 || strings.Contains(body, "Canceled") || !ticketButton(t, body) {
		t.Errorf("a row with an ID nobody has answered newer was dropped (status %d)", rec.Code)
	}
}

// A bill moved to a new day where only one scan's row was replaced: the other
// row still says the old day, though the same event ID has a newer answer.
func TestShowPagePartlyMovedBillRedirects(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	oldDay, newDay := showDay(), showDay().AddDate(0, 0, 14)
	a := listed(actAt("a", oldDay), t0, []string{"fest"}, "Alpha", "Beta")
	b := listed(actAt("b", oldDay), t0, []string{"fest"}, "Alpha", "Beta")
	a2 := listed(actAt("a", newDay), t0.Add(time.Hour), []string{"fest"}, "Alpha", "Beta")
	store(t, pool, a, b, a2)
	if _, err := pool.Exec(context.Background(), `UPDATE concerts SET superseded_by = $2 WHERE dedup_key = $1`, a.DedupKey, a2.DedupKey); err != nil {
		t.Fatal(err)
	}
	rec := fetch(r, http.MethodGet, eventKeyOf(a))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/shows/"+eventKeyOf(a2) {
		t.Fatalf("old day answers %d to %q; want a redirect to the new day", rec.Code, rec.Header().Get("Location"))
	}
	if got := fetch(r, http.MethodGet, eventKeyOf(a2)); got.Code != 200 {
		t.Errorf("new day answers %d", got.Code)
	}
}

func TestShowPageTitleRule(t *testing.T) {
	day := showDay()
	for name, tc := range map[string]struct {
		eventName string
		lineup    []string
		rowArtist string
		want      string
		listed    bool
	}{
		"promoter title kept":                     {"The Big Tour", []string{"Alpha", "Beta"}, "alpha", "The Big Tour", true},
		"title repeating a lineup name dropped":   {"Alpha", []string{"Alpha", "Beta"}, "zz profile", "Alpha and 1 more at Crystal Ballroom", true},
		"repeat in another spelling dropped":      {"ALPHA!", []string{"Alpha"}, "mkb", "Alpha at Crystal Ballroom", false},
		"no lineup keeps the title":               {"Alpha", nil, "alpha", "Alpha", false},
		"neither lineup nor title":                {"", nil, "alpha", "Concert at Crystal Ballroom", false},
		"lineup, no title":                        {"", []string{"Alpha", "Beta", "Gamma"}, "gamma", "Alpha and 2 more at Crystal Ballroom", true},
		"promoter title beside a one-name lineup": {"Alpha: Live 2027", []string{"Alpha"}, "alpha", "Alpha: Live 2027", true},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testdb.Isolated(t, "../../migrations")
			r, _ := showRouter(pool, nil)
			c := listed(actAt(tc.rowArtist, day), t0, []string{"e1"}, tc.lineup...)
			c.EventName = tc.eventName
			store(t, pool, c)
			body := fetch(r, http.MethodGet, eventKeyOf(c)).Body.String()
			if got := ogTitle(t, body); got != tc.want {
				t.Errorf("og:title = %q, want %q", got, tc.want)
			}
			if h := elements(t, body, "h1"); len(h) != 1 || text(h[0]) != tc.want {
				t.Errorf("heading differs from the title")
			}
			if (len(listItems(t, body)) > 0) != tc.listed {
				t.Errorf("lineup listed = %v, want %v", listItems(t, body), tc.listed)
			}
		})
	}
}

// What the title is does not depend on whose scans stored rows: add a row for
// an act another person follows and the page does not change.
func TestShowPageTitleDoesNotChangeWithWhoIsFollowed(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	day := showDay()
	bill := []string{"Alpha", "Beta", "Gamma"}
	one := listed(actAt("alpha", day), t0, []string{"e1"}, bill...)
	one.EventName = "Alpha"
	store(t, pool, one)
	before := fetch(r, http.MethodGet, eventKeyOf(one)).Body.String()

	two := listed(actAt("gamma (their spelling)", day), t0, []string{"e1"}, bill...)
	two.EventName = "Alpha"
	three := listed(actAt("beta", day), t0, []string{"e1"}, bill...)
	three.EventName = "Alpha"
	store(t, pool, two, three)
	after := fetch(r, http.MethodGet, eventKeyOf(one)).Body.String()
	if before != after {
		t.Error("the page changed when more of the bill's acts were matched by other people's scans")
	}
	if ogTitle(t, after) != "Alpha and 2 more at Crystal Ballroom" {
		t.Errorf("og:title = %q", ogTitle(t, after))
	}
}

func TestShowPageTimeNeedsAOneNameLineup(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	day := showDay()
	solo := listed(actAt("solo", day), t0, []string{"e1"}, "Solo")
	// One followed act of a three-act bill: one stored row, a longer lineup.
	big := listed(actAt("alpha", day), t0, []string{"e2"}, "Alpha", "Beta", "Gamma")
	big.Venue = "Roseland"
	big.DedupKey = concerts.DedupKey(big.Artist.Name, big.LocalDay(), big.Venue, big.City)
	store(t, pool, solo, big)
	if body := fetch(r, http.MethodGet, eventKeyOf(solo)).Body.String(); !strings.Contains(body, "8:00 PM") {
		t.Error("a one-name lineup has no time")
	}
	if body := fetch(r, http.MethodGet, eventKeyOf(big)).Body.String(); strings.Contains(body, "8:00 PM") {
		t.Error("a bill shows the time of whichever act somebody followed")
	}
}

func TestShowPageListsTwelveThenHowManyMore(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	var names []string
	for i := 0; i < 15; i++ {
		names = append(names, fmt.Sprintf("Act %02d", i))
	}
	c := listed(actAt("act 03", showDay()), t0, []string{"e1"}, names...)
	store(t, pool, c)
	items := listItems(t, fetch(r, http.MethodGet, eventKeyOf(c)).Body.String())
	if len(items) != 13 || items[0] != "Act 00" || items[11] != "Act 11" || items[12] != "and 3 more" {
		t.Errorf("items = %q", items)
	}
}

func TestShowPageLeavesACanceledActOffTheBillUnlessAllAre(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	day := showDay()
	live := listed(actAt("a", day), t0, []string{"e1"}, "Alpha", "Beta")
	gone := listed(actAt("b", day), t0, []string{"e2"}, "Gone Act", "Alpha")
	gone.Status = concerts.StatusCanceled
	store(t, pool, live, gone)
	items := listItems(t, fetch(r, http.MethodGet, eventKeyOf(live)).Body.String())
	if strings.Join(items, "|") != "Alpha|Beta" {
		t.Errorf("bill = %q, want the canceled row's act left off", items)
	}

	pool2 := testdb.Isolated(t, "../../migrations")
	r2, _ := showRouter(pool2, nil)
	all := listed(actAt("a", day), t0, []string{"e1"}, "Alpha", "Beta")
	all.Status = concerts.StatusCanceled
	store(t, pool2, all)
	body := fetch(r2, http.MethodGet, eventKeyOf(all)).Body.String()
	if !strings.Contains(body, "Canceled") || strings.Join(listItems(t, body), "|") != "Alpha|Beta" {
		t.Errorf("a wholly canceled show lost its bill: %q", listItems(t, body))
	}
}

// A discover-only festival: discover shows four acts of it, the page all of them.
func TestShowPageListsTheWholeBillOfADiscoverOnlyShow(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	start := time.Now().UTC().AddDate(0, 0, 10).Truncate(time.Hour)
	ev := dcEvent("Big Fest", start)
	ev.LocalDate = start.Format("2006-01-02")
	ev.Lineup = nil
	for i := 0; i < 40; i++ {
		ev.Lineup = append(ev.Lineup, ticketmaster.Attraction{ID: fmt.Sprint("K", i), Name: fmt.Sprintf("Fest Act %02d", i)})
	}
	d, _ := newDiscover([][]byte{blobOf(t, ev)})
	d.now = time.Now
	if got := len(concerts.FromCachedTicketmaster([][]byte{blobOf(t, ev)}, time.Time{})); got != concerts.DiscoverMaxActs {
		t.Fatalf("discover cuts the bill to %d acts, the test assumed %d", got, concerts.DiscoverMaxActs)
	}
	r, _ := showRouter(pool, d)
	rec := fetch(r, http.MethodGet, concerts.EventKey(ev.LocalDate, ev.Venue.Name, ev.Venue.City))
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	items := listItems(t, body)
	if len(items) != 13 || items[0] != "Fest Act 00" || items[12] != "and 28 more" {
		t.Errorf("items = %q", items)
	}
	if got := ogTitle(t, body); got != "Big Fest" {
		t.Errorf("og:title = %q", got)
	}
}

// While discover's first load is failing it holds no set. Both requests of a
// pair, the one that tried and the one inside the backoff, are a 503, never a
// 404 that says the show is gone.
func TestShowPageIs503WhileDiscoverCannotLoad(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	calls := 0
	d := &DiscoverHandler{now: time.Now}
	d.blobs = func(context.Context) ([][]byte, error) { calls++; return nil, errors.New("database down") }
	r, _ := showRouter(pool, d)
	key := strings.Repeat("cd", 32)
	for i := 1; i <= 2; i++ {
		rec := fetch(r, http.MethodGet, key)
		if rec.Code != http.StatusServiceUnavailable || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
			t.Errorf("request %d = %d %q, want a plain-text 503", i, rec.Code, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("request %d cache = %q", i, rec.Header().Get("Cache-Control"))
		}
	}
	if calls != 1 {
		t.Errorf("source consulted %d times; the second request was inside the backoff", calls)
	}
	// The endpoint itself still answers 200 with an empty list.
	rec := httptest.NewRecorder()
	d.Get(rec, httptest.NewRequest(http.MethodGet, "/api/discover?lat=40.7&lng=-74", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"events":[]`) {
		t.Errorf("GET /api/discover = %d %s", rec.Code, rec.Body)
	}
}

func TestShowPageTrailingSlashAndInviteLink(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	c := listed(actAt("a", showDay()), t0, []string{"e1"}, "Alpha")
	store(t, pool, c)
	for _, key := range []string{eventKeyOf(c), eventKeyOf(c) + "/"} {
		rec := fetch(r, http.MethodGet, key)
		if rec.Code != 200 {
			t.Fatalf("%q answers %d", key[len(key)-2:], rec.Code)
		}
		if !regexp.MustCompile(`href="https://concertfinder\.test/login\?ask=1"`).MatchString(rec.Body.String()) {
			t.Error(`"Ask for an invite" does not open /login?ask=1`)
		}
	}
	if rec := fetch(r, http.MethodGet, strings.Repeat("ab", 32)+"/"); rec.Code != 404 {
		t.Errorf("unknown key with a slash = %d", rec.Code)
	}
	if !strings.Contains(fetch(r, http.MethodGet, eventKeyOf(c)).Body.String(), "Show details from Ticketmaster.") {
		t.Error("no Ticketmaster credit beside a lineup")
	}
}

// The share sheet's title is the listing's title or the venue, never an act:
// a client's acts are the ones its owner follows, in their profile's spelling
// (CFI-1, CFI-5).
func TestSiteShareTitleNamesNoArtist(t *testing.T) {
	src := readRepoFile(t, "web/src/lib/share.ts")
	i := strings.Index(src, "export function showTitle")
	if i < 0 {
		t.Fatal("showTitle is gone")
	}
	body := src[i : i+strings.Index(src[i:], "\n}\n")]
	for _, bad := range []string{"acts", "artist"} {
		if strings.Contains(body, bad) {
			t.Errorf("showTitle reads %q", bad)
		}
	}
	for _, want := range []string{"event.name", "Concert at ${event.venue}"} {
		if !strings.Contains(body, want) {
			t.Errorf("showTitle lacks %q", want)
		}
	}
}
