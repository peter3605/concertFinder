package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/net/html"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// The share page (CF-B45a, docs/specs/share-page.md): what it renders, what it
// refuses to, and that nothing about a person can reach it.

var venueZone = time.FixedZone("PST", -8*3600)

// showDay is a venue day well ahead of today.
func showDay() time.Time {
	d := time.Now().UTC().AddDate(0, 0, 30)
	return time.Date(d.Year(), d.Month(), d.Day(), 20, 0, 0, 0, venueZone)
}

func actAt(name string, start time.Time) concerts.Concert {
	c := concerts.Concert{
		Artist:    concerts.ArtistRef{Name: name},
		Date:      start,
		LocalDate: start.Format("2006-01-02"),
		Venue:     "Crystal Ballroom",
		City:      "Portland",
		State:     "OR",
		Country:   "US",
		Latitude:  45.52,
		Longitude: -122.68,
		Links:     []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/abc"}},
	}
	c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	return c
}

// listed makes c a row a Ticketmaster listing vouches for: event IDs, the time
// Ticketmaster answered, and the lineup it named. The row's own artist name stays
// what the scan that wrote it called the act, which is not what the page prints.
func listed(c concerts.Concert, asOf time.Time, ids []string, lineup ...string) concerts.Concert {
	c.AsOf, c.EventIDs, c.Lineup = asOf, ids, lineup
	return c
}

var t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func eventKeyOf(c concerts.Concert) string { return concerts.EventKey(c.LocalDay(), c.Venue, c.City) }

func store(t *testing.T, pool *pgxpool.Pool, cs ...concerts.Concert) {
	t.Helper()
	var rows []db.ConcertRow
	for _, c := range cs {
		if c.DedupKey == "" {
			c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
		}
		r, err := concerts.RowOf(c)
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, r)
	}
	if err := db.UpsertConcerts(context.Background(), pool, rows); err != nil {
		t.Fatal(err)
	}
}

func showRouter(pool *pgxpool.Pool, d *DiscoverHandler) (chi.Router, *ShowHandler) {
	h := &ShowHandler{Pool: pool, Discover: d, BaseURL: "https://concertfinder.test", AppStoreURL: AppStoreURL}
	r := chi.NewRouter()
	h.Mount(r, auth.NewIPRateLimit(1000, 1000).Middleware)
	return r, h
}

func fetch(r http.Handler, method, key string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/shows/"+key, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func parse(t *testing.T, body string) *html.Node {
	t.Helper()
	n, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func walk(n *html.Node, f func(*html.Node)) {
	f(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, f)
	}
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func text(n *html.Node) string {
	var b strings.Builder
	walk(n, func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
		}
	})
	return b.String()
}

// metas returns every meta tag's content keyed by its property or name.
func metas(t *testing.T, body string) map[string]string {
	out := map[string]string{}
	walk(parse(t, body), func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "meta" {
			k := attr(n, "property")
			if k == "" {
				k = attr(n, "name")
			}
			if k != "" {
				out[k] = attr(n, "content")
			}
		}
	})
	return out
}

func elements(t *testing.T, body, tag string) []*html.Node {
	var out []*html.Node
	walk(parse(t, body), func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == tag {
			out = append(out, n)
		}
	})
	return out
}

func TestShowPageRendersAStoredShow(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	start := showDay()
	// Three scans' rows, named as their profiles spell the acts; the page names
	// them as Ticketmaster does.
	bill := []string{"Third Act", "Second Act", "Headliner"}
	a := listed(actAt("headliner", start), t0, []string{"e1"}, bill...)
	b := listed(actAt("second act (profile)", start.Add(-time.Hour)), t0, []string{"e1"}, bill...)
	c := listed(actAt("third", start.Add(-2*time.Hour)), t0, []string{"e1"}, bill...)
	b.Links = []concerts.TicketLink{{Source: concerts.SourceOfficial, URL: "https://band.example/tour"}}
	store(t, pool, a, b, c)
	r, _ := showRouter(pool, nil)

	rec := fetch(r, http.MethodGet, eventKeyOf(a))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{start.Format("Monday, January 2, 2006"), "Crystal Ballroom", "Portland, OR",
		"https://www.ticketmaster.com/event/abc", "https://band.example/tour",
		"Show details from Ticketmaster.", "Get the iPhone app", AppStoreURL, "Ask for an invite"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// Each artist once, in the list.
	var names []string
	for _, li := range elements(t, body, "li") {
		names = append(names, strings.TrimSpace(text(li)))
	}
	if strings.Join(names, "|") != "Third Act|Second Act|Headliner" {
		t.Errorf("acts listed = %v, want each of the three once, in order", names)
	}
	// Several acts: no single time.
	if strings.Contains(body, "8:00 PM") {
		t.Error("a bill shows one act's time")
	}
	for _, own := range []string{"second act (profile)", "headliner</", ">third<"} {
		if strings.Contains(body, own) {
			t.Errorf("page prints a stored row's own artist name %q", own)
		}
	}
}

func TestShowPageSingleActShowsItsTime(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	a := listed(actAt("solo artist", showDay()), t0, []string{"e1"}, "Solo Artist")
	store(t, pool, a)
	r, _ := showRouter(pool, nil)
	body := fetch(r, http.MethodGet, eventKeyOf(a)).Body.String()
	if !strings.Contains(body, "Solo Artist at Crystal Ballroom") {
		t.Error("the heading is not Ticketmaster's name for the act")
	}
	if !strings.Contains(body, "8:00 PM") {
		t.Error("a single act's time is missing")
	}
	if n := len(elements(t, body, "li")); n != 0 {
		t.Errorf("a single act is also listed beneath its own heading (%d items)", n)
	}
}

func TestShowPageOpenGraphAndTwitterTags(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	day := showDay()
	desc := day.Format("Mon, Jan 2") + " · Portland, OR"

	one := listed(actAt("solo", day), t0, []string{"e1"}, "Solo Artist")
	abc := []string{"Alpha", "Bravo", "Charlie"}
	multi1 := listed(actAt("a", day), t0, []string{"e2"}, abc...)
	multi2 := listed(actAt("b", day.Add(time.Hour)), t0, []string{"e2"}, abc...)
	multi3 := listed(actAt("c", day.Add(2*time.Hour)), t0, []string{"e2"}, abc...)
	multi1.Venue, multi2.Venue, multi3.Venue = "Aladdin Theater", "Aladdin Theater", "Aladdin Theater"
	titled := listed(actAt("opener", day), t0, []string{"e3"}, "Opener", "Closer")
	titled.Venue = "Roseland"
	titled.EventName = "The Big Winter Tour"
	titled2 := titled
	titled2.Artist.Name = "closer"
	for _, c := range []*concerts.Concert{&multi1, &multi2, &multi3, &titled, &titled2} {
		c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	}
	store(t, pool, one, multi1, multi2, multi3, titled, titled2)

	for name, tc := range map[string]struct{ key, title string }{
		"one act":        {eventKeyOf(one), "Solo Artist at Crystal Ballroom"},
		"several acts":   {eventKeyOf(multi1), "Alpha and 2 more at Aladdin Theater"},
		"promoter title": {eventKeyOf(titled), "The Big Winter Tour"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := fetch(r, http.MethodGet, tc.key)
			m := metas(t, rec.Body.String())
			want := map[string]string{
				"og:title": tc.title, "og:description": desc, "og:url": "https://concertfinder.test/shows/" + tc.key,
				"og:type": "website", "og:image": "https://concertfinder.test/og.png",
				"twitter:card": "summary_large_image", "twitter:title": tc.title, "twitter:description": desc,
				"twitter:image": "https://concertfinder.test/og.png", "robots": "noindex",
			}
			for k, v := range want {
				if m[k] != v {
					t.Errorf("%s = %q, want %q", k, m[k], v)
				}
			}
			if ti := elements(t, rec.Body.String(), "title"); len(ti) != 1 || text(ti[0]) != tc.title {
				t.Errorf("<title> is not %q", tc.title)
			}
		})
	}

	// A label leads the description.
	can := actAt("Lost Show", day)
	can.Status = concerts.StatusCanceled
	can.Venue = "Wonder Ballroom"
	can.DedupKey = concerts.DedupKey(can.Artist.Name, can.LocalDay(), can.Venue, can.City)
	store(t, pool, can)
	m := metas(t, fetch(r, http.MethodGet, eventKeyOf(can)).Body.String())
	if m["og:description"] != "Canceled · "+desc {
		t.Errorf("og:description = %q", m["og:description"])
	}
}

func TestShowPageHostileTextComesOutHarmless(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	hostile := `<script>alert(1)</script>"'><img src=x onerror=alert(2)>&amp;`
	c := listed(actAt("profile name", showDay()), t0, []string{"e1"}, hostile, "Second")
	c.Venue = `Hall "` + hostile
	c.EventName = `Tour ` + hostile
	c.Links = []concerts.TicketLink{
		{Source: concerts.SourceTicketmaster, URL: `https://www.ticketmaster.com/e?a="><script>alert(3)</script>`},
		{Source: concerts.SourceOfficial, URL: `javascript:alert(4)`},
		{Source: concerts.SourceSongkick, URL: `data:text/html,<script>alert(5)</script>`},
	}
	c2 := c
	c2.Artist.Name = "second"
	c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	c2.DedupKey = concerts.DedupKey(c2.Artist.Name, c2.LocalDay(), c2.Venue, c2.City)
	store(t, pool, c, c2)

	rec := fetch(r, http.MethodGet, eventKeyOf(c))
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	root := parse(t, body)
	walk(root, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		switch n.Data {
		case "script", "img":
			t.Errorf("hostile text became a <%s> element", n.Data)
		}
		for _, a := range n.Attr {
			if strings.HasPrefix(a.Key, "on") {
				t.Errorf("hostile text became an %s attribute", a.Key)
			}
			if n.Data == "a" && a.Key == "href" && !strings.HasPrefix(a.Val, "https://") && !strings.HasPrefix(a.Val, "http://") && !strings.HasPrefix(a.Val, "/") {
				t.Errorf("href %q is not http(s)", a.Val)
			}
		}
	})
	for _, bad := range []string{"javascript:", "data:text"} {
		if strings.Contains(body, bad) {
			t.Errorf("body holds %q", bad)
		}
	}
	// The text survives as text, in the body and in the head.
	m := metas(t, body)
	if !strings.Contains(m["og:title"], "Tour "+hostile) || !strings.Contains(m["twitter:title"], hostile) {
		t.Errorf("head titles lost the text: %q", m["og:title"])
	}
	if !strings.Contains(text(root), `Hall "`+hostile) {
		t.Error("venue text did not survive as text")
	}
	var items []string
	for _, li := range elements(t, body, "li") {
		items = append(items, text(li))
	}
	if len(items) == 0 || items[0] != hostile {
		t.Errorf("lineup text did not survive as text: %q", items)
	}
	if !strings.Contains(body, "&lt;script&gt;") {
		t.Error("expected the text to be escaped")
	}
	// The one safe link is still there, its markup inert.
	var hrefs []string
	for _, a := range elements(t, body, "a") {
		if strings.Contains(attr(a, "href"), "ticketmaster.com") {
			hrefs = append(hrefs, attr(a, "href"))
		}
	}
	if len(hrefs) != 1 {
		t.Errorf("ticketmaster links = %v", hrefs)
	}
}

func TestShowPageNotFoundIsTheFriendlyPage(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	past := actAt("Yesterday Band", time.Now().UTC().AddDate(0, 0, -3))
	store(t, pool, past)
	absent := strings.Repeat("ab", 32)

	for name, key := range map[string]string{
		"unknown key": absent,
		"too short":   "abc123",
		"uppercase":   strings.ToUpper(absent),
		"not hex":     strings.Repeat("zz", 32),
		"injection":   "x'%20OR%201=1--",
		"too long":    absent + "00",
		"a past show": eventKeyOf(past),
	} {
		t.Run(name, func(t *testing.T) {
			rec := fetch(r, http.MethodGet, key)
			if rec.Code != 404 {
				t.Fatalf("status %d", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, "This show isn&#39;t listed anymore") && !strings.Contains(body, "This show isn't listed anymore") {
				t.Errorf("not the friendly page: %.200s", body)
			}
			if strings.Contains(body, `id="root"`) {
				t.Error("answered with the SPA's index.html")
			}
			for _, want := range []string{"It may have happened already.", "Get the iPhone app", "Ask for an invite"} {
				if !strings.Contains(body, want) {
					t.Errorf("404 page lacks %q", want)
				}
			}
			if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Robots-Tag") != "noindex" {
				t.Errorf("headers %v", rec.Header())
			}
			if metas(t, body)["robots"] != "noindex" {
				t.Error("no robots meta")
			}
		})
	}
}

func TestShowPageCanceledHasItsLabelAndNoTicketButton(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	c := actAt("Cancelled Act", showDay())
	c.Status = concerts.StatusCanceled
	store(t, pool, c)
	body := fetch(r, http.MethodGet, eventKeyOf(c)).Body.String()
	if !strings.Contains(body, `<span class="label">Canceled</span>`) {
		t.Error("no Canceled label")
	}
	var link *html.Node
	for _, a := range elements(t, body, "a") {
		if strings.Contains(attr(a, "href"), "ticketmaster.com") {
			link = a
		}
	}
	if link == nil || text(link) != "Event page" {
		t.Fatalf("link = %v, want plain text Event page", link)
	}
	if strings.Contains(attr(link, "class"), "button") {
		t.Error("a canceled show has a ticket button")
	}
	if attr(link, "rel") != "noopener noreferrer" {
		t.Errorf("rel = %q", attr(link, "rel"))
	}

	// A postponed one keeps its button.
	p := actAt("Postponed Act", showDay())
	p.Status = concerts.StatusPostponed
	store(t, pool, p)
	body = fetch(r, http.MethodGet, eventKeyOf(p)).Body.String()
	if !ticketButton(t, body) || !strings.Contains(body, "Postponed") {
		t.Error("a postponed show lost its button or label")
	}
}

func TestShowPageMovedShowRedirectsOnceToTheLiveOne(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	day := showDay()
	oldDay, newDay, thirdDay := day, day.AddDate(0, 0, 14), day.AddDate(0, 0, 28)
	y, x, z := actAt("Mover", oldDay), actAt("Mover", newDay), actAt("Mover", thirdDay)
	store(t, pool, y, x, z)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE concerts SET superseded_by = $2 WHERE dedup_key = $1`, y.DedupKey, x.DedupKey); err != nil {
		t.Fatal(err)
	}

	rec := fetch(r, http.MethodGet, eventKeyOf(y))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/shows/"+eventKeyOf(x) {
		t.Fatalf("got %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("redirect cache = %q", rec.Header().Get("Cache-Control"))
	}
	if got := fetch(r, http.MethodGet, eventKeyOf(x)); got.Code != 200 {
		t.Errorf("the live show answers %d", got.Code)
	}

	// Moved twice: the first link goes to its direct replacement, which goes to
	// the live one, a step per request. It is never a 404.
	if _, err := pool.Exec(ctx, `UPDATE concerts SET superseded_by = $2 WHERE dedup_key = $1`, x.DedupKey, z.DedupKey); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{eventKeyOf(y): eventKeyOf(x), eventKeyOf(x): eventKeyOf(z)} {
		rec := fetch(r, http.MethodGet, from)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/shows/"+to {
			t.Errorf("%s.. answers %d to %q, want a redirect to the direct replacement", from[:6], rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := fetch(r, http.MethodGet, eventKeyOf(z)); rec.Code != 200 {
		t.Errorf("the live show answers %d", rec.Code)
	}
}

func TestShowPageServesAShowOnlyDiscoverHolds(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	start := time.Now().UTC().AddDate(0, 0, 10).Truncate(time.Hour)
	ev := dcEvent("Cache Only Band", start)
	ev.LocalDate = start.Format("2006-01-02")
	d, _ := newDiscover([][]byte{blobOf(t, ev)})
	d.now = time.Now
	r, _ := showRouter(pool, d)

	key := concerts.EventKey(ev.LocalDate, ev.Venue.Name, ev.Venue.City)
	rec := fetch(r, http.MethodGet, key)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Cache Only Band") || !strings.Contains(rec.Body.String(), "9:30 Club") {
		t.Fatalf("status %d: %.300s", rec.Code, rec.Body)
	}
	// A key it holds nowhere is still a 404.
	if rec := fetch(r, http.MethodGet, strings.Repeat("cd", 32)); rec.Code != 404 {
		t.Errorf("unknown key answers %d", rec.Code)
	}
}

func TestShowPageHoldsNothingFromSpotify(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	c := actAt("Profile Artist", showDay())
	c.Artist.ID = "4tZwfgrHOc3mvqYlEYSvVi"
	c.Artist.Genres = []string{"zzgenre"}
	c.Reason = "You follow them"
	c.Subscribed, c.Saved = true, true
	store(t, pool, c)
	// A row written the old way, before the shared row dropped identity.
	legacy := actAt("Legacy Artist", showDay())
	legacy.Venue = "Old Hall"
	legacy.DedupKey = concerts.DedupKey(legacy.Artist.Name, legacy.LocalDay(), legacy.Venue, legacy.City)
	if _, err := pool.Exec(context.Background(), `INSERT INTO concerts (dedup_key, data, event_date, event_key) VALUES ($1,
		'{"artist":{"id":"5zzLEGACYID0000000000","name":"Legacy Artist","genres":["zzgenre"]},"date":"2099-01-01T20:00:00Z","local_date":"2099-01-01","venue":"Old Hall","city":"Portland","reason":"You follow them","links":[]}',
		'2099-01-01', $2)`, legacy.DedupKey, concerts.EventKey("2099-01-01", "Old Hall", "Portland")); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{eventKeyOf(c), concerts.EventKey("2099-01-01", "Old Hall", "Portland")} {
		rec := fetch(r, http.MethodGet, key)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		low := strings.ToLower(rec.Body.String())
		for _, bad := range []string{"4tzwfgrhoc3mvqyleysvvi", "5zzlegacyid", "zzgenre", "you follow", "spotify", "subscribed", "saved"} {
			if strings.Contains(low, bad) {
				t.Errorf("page holds %q", bad)
			}
		}
	}
}

func TestShowPageSetsNoCookieAndIgnoresTheSession(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	c := actAt("Same For All", showDay())
	store(t, pool, c)
	anon := fetch(r, http.MethodGet, eventKeyOf(c))
	signed := fetch(r, http.MethodGet, eventKeyOf(c), &http.Cookie{Name: "cf_session", Value: "some-session"}, &http.Cookie{Name: "cf_csrf", Value: "x"})
	if anon.Body.String() != signed.Body.String() {
		t.Error("the page differs with a session")
	}
	for _, rec := range []*httptest.ResponseRecorder{anon, signed, fetch(r, http.MethodGet, strings.Repeat("ab", 32))} {
		if v := rec.Header().Values("Set-Cookie"); len(v) != 0 {
			t.Errorf("Set-Cookie: %v", v)
		}
	}
}

func TestShowPageHeadersHeadAndLimit(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	r, _ := showRouter(pool, nil)
	c := actAt("Headers Band", showDay())
	store(t, pool, c)
	get := fetch(r, http.MethodGet, eventKeyOf(c))
	if get.Header().Get("Cache-Control") != "public, max-age=300" || get.Header().Get("X-Robots-Tag") != "noindex" {
		t.Errorf("GET headers %v", get.Header())
	}
	if metas(t, get.Body.String())["robots"] != "noindex" {
		t.Error("no robots meta")
	}
	head := fetch(r, http.MethodHead, eventKeyOf(c))
	if head.Code != 200 || head.Header().Get("Cache-Control") != get.Header().Get("Cache-Control") ||
		head.Header().Get("X-Robots-Tag") != "noindex" {
		t.Errorf("HEAD = %d %v", head.Code, head.Header())
	}
	if h := fetch(r, http.MethodHead, strings.Repeat("ab", 32)); h.Code != 404 {
		t.Errorf("HEAD of an unknown key = %d", h.Code)
	}

	// Over its own limit: 429 in plain text.
	h := &ShowHandler{Pool: pool, BaseURL: "https://concertfinder.test", AppStoreURL: AppStoreURL}
	lim := chi.NewRouter()
	h.Mount(lim, auth.NewIPRateLimit(0.001, 2).Middleware)
	var last *httptest.ResponseRecorder
	for i := 0; i < 3; i++ {
		last = fetch(lim, http.MethodGet, eventKeyOf(c))
	}
	if last.Code != http.StatusTooManyRequests || !strings.HasPrefix(last.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("third request = %d %q", last.Code, last.Header().Get("Content-Type"))
	}
}

// The ID the page links to is the one the site and the app use.
func TestShowPageAppStoreIDMatchesTheSite(t *testing.T) {
	link := readRepoFile(t, "web/src/lib/app-store.ts")
	_, id, _ := appStoreIDs(t, "", link, "")
	if id == "" || !strings.HasSuffix(AppStoreURL, "/id"+id) {
		t.Errorf("AppStoreURL %q does not carry app-store.ts's ID %q", AppStoreURL, id)
	}
}
