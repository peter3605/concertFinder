package http

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
)

// ShowHandler serves GET and HEAD /shows/{event_key}: the public page a shared
// link opens (CF-B45a, docs/specs/share-page.md).
//
// Like /api/discover it is a page a stranger can fetch, and what makes that
// safe is what it cannot do. It reads `concerts` and the discover view's cached
// candidate set and nothing else: no user table, no session, no Ticketmaster
// call, no cookie.
//
// Whose names it prints is the load-bearing part (CFI-1, CFI-5). A stored row's
// artist name is the profile's spelling for a Spotify user's scan, and the rows
// are only the acts somebody's scan matched, so printing them would show one
// person's taste in their spelling. The page prints the Ticketmaster lineup
// (`concerts.tm_lineup`, or the cached listing's own for a discover-only show)
// and the listing's own title, and nothing else of a row's artist: no ID, genre
// or reason. A show with neither a lineup nor a title says "Concert at <venue>". Answers: 404
// for an unknown, malformed or past show, 302 for a moved one, 503 (plain
// text) when either source cannot be read, and the same with a trailing slash.
type ShowHandler struct {
	Pool *pgxpool.Pool
	// Discover supplies the cached candidate set for a show no signed-in scan
	// has stored. Nil means there is no such set.
	Discover *DiscoverHandler
	// BaseURL is SITE_BASE_URL, which the canonical link and the image are built from.
	BaseURL string
	// AppStoreURL is the listing the "Get the iPhone app" link opens.
	AppStoreURL string

	now func() time.Time
}

// ShowCacheMaxAge is how long a browser or a link-preview fetcher may reuse a
// page. A status can change, so not long.
const ShowCacheMaxAge = 300

// AppStoreURL is the listing the page's "Get the iPhone app" link opens. The ID
// is the one in web/src/lib/app-store.ts, which show_test.go pins.
const AppStoreURL = "https://apps.apple.com/app/id6838972709"

var eventKeyPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Mount registers GET and HEAD (link-preview fetchers send HEAD) behind the
// page's own per-address limiter, which the caller builds once for the process.
func (h *ShowHandler) Mount(r chi.Router, limiter func(http.Handler) http.Handler) {
	// Only a 200 page is cacheable. Every other answer, the limiter's 429
	// included, is no-store, so the header is set before the limiter runs and a
	// page overwrites it.
	guarded := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			limiter(next).ServeHTTP(w, req)
		})
	}
	for _, path := range []string{"/shows/{event_key}", "/shows/{event_key}/"} {
		r.With(guarded).Get(path, h.Get)
		r.With(guarded).Head(path, h.Get)
	}
}

func (h *ShowHandler) clock() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

func (h *ShowHandler) Get(w http.ResponseWriter, r *http.Request) {
	// Whatever the answer, none of it belongs in a search index and none of it
	// is personal.
	w.Header().Set("X-Robots-Tag", "noindex")
	key := chi.URLParam(r, "event_key")
	if !eventKeyPattern.MatchString(key) {
		h.notFound(w)
		return
	}
	ctx := r.Context()
	now := h.clock()

	live, err := db.ShowRowsByEventKey(ctx, h.Pool, key)
	if err != nil {
		h.failed(w, err)
		return
	}
	replacements, err := db.ReplacementRowsFor(ctx, h.Pool, key)
	if err != nil {
		h.failed(w, err)
		return
	}
	if rows := dropStaleRows(live, replacements); len(rows) > 0 {
		h.render(w, key, decodeShowRows(rows), now)
		return
	}
	// Nothing live is left: the show moved. One step per request, to the direct
	// replacement, even if that was replaced too; never to this same key.
	for _, c := range decodeShowRows(replacements) {
		if to := concerts.EventKey(c.LocalDay(), c.Venue, c.City); to != key {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/shows/"+to, http.StatusFound)
			return
		}
	}
	if h.Discover != nil {
		match, err := h.Discover.ShowCandidates(ctx, key)
		if err != nil {
			h.failed(w, err)
			return
		}
		if len(match) > 0 {
			h.render(w, key, match, now)
			return
		}
	}
	h.notFound(w)
}

// dropStaleRows leaves out a live row that a newer Ticketmaster answer has
// overtaken. The rows of one bill come from different people's scans, so one
// can still say "on sale" after another learned the show was canceled or
// moved: a row is stale when it has event IDs (at least one) and every one of
// them is on a row with a newer as_of, either a sibling or the row a sibling
// was replaced by. Without this the most-alive-wins rule that merges listings
// would not apply across scans, and the page would sell tickets to a canceled
// show.
func dropStaleRows(live, replacements []db.ShowRow) []db.ShowRow {
	newer := append(append([]db.ShowRow(nil), live...), replacements...)
	var out []db.ShowRow
	for _, l := range live {
		if !overtaken(l, newer) {
			out = append(out, l)
		}
	}
	return out
}

func overtaken(l db.ShowRow, others []db.ShowRow) bool {
	if len(l.EventIDs) == 0 {
		return false
	}
	for _, id := range l.EventIDs {
		covered := false
		for _, o := range others {
			if o.DedupKey == l.DedupKey || o.AsOf == nil || (l.AsOf != nil && !o.AsOf.After(*l.AsOf)) {
				continue
			}
			for _, oid := range o.EventIDs {
				if oid == id {
					covered = true
					break
				}
			}
			if covered {
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

// decodeShowRows decodes the bodies it can; a body that does not decode is
// skipped, as the other readers of this table do. The lineup comes from its own
// column, never the body.
func decodeShowRows(rows []db.ShowRow) []concerts.Concert {
	var out []concerts.Concert
	for _, r := range rows {
		var c concerts.Concert
		if err := json.Unmarshal(r.Data, &c); err != nil {
			continue
		}
		c.Lineup = r.Lineup
		out = append(out, c)
	}
	return out
}

func (h *ShowHandler) failed(w http.ResponseWriter, err error) {
	slog.Warn("show page: read failed", "err", err)
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "this page is unavailable right now", http.StatusServiceUnavailable)
}

func (h *ShowHandler) notFound(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_ = showTemplates.ExecuteTemplate(w, "notfound", h.chrome())
}

// render answers 200 for the event the rows form, unless its day has passed by
// the feed's own rule (the start of the current UTC day), which is a 404.
func (h *ShowHandler) render(w http.ResponseWriter, key string, cs []concerts.Concert, now time.Time) {
	cs = concerts.Apply(cs, concerts.Filters{DateFrom: startOfUTCDay(now)})
	// By start, then by key: the same order whichever scan wrote a row first.
	sort.SliceStable(cs, func(i, j int) bool {
		if !cs[i].Date.Equal(cs[j].Date) {
			return cs[i].Date.Before(cs[j].Date)
		}
		return cs[i].DedupKey < cs[j].DedupKey
	})
	ev, rows := showEvent(cs, key)
	if ev == nil {
		h.notFound(w)
		return
	}
	page := h.pageOf(*ev, rows)
	w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", ShowCacheMaxAge))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := showTemplates.ExecuteTemplate(w, "show", page); err != nil {
		slog.Warn("show page: render failed", "err", err)
	}
}

// showEvent works out the show once, in the order the spec gives. The status
// comes from every row of the show. Then the rows the page may not use are
// dropped: when the show as a whole is not canceled, the rows marked canceled
// (an act that dropped off a bill that is still on), and then, when any
// remaining row has a Ticketmaster lineup, the rows without one (they can only
// point at an act the page does not name). The event is grouped again from
// what is left, so its time, links and venue all follow, and no rule is
// applied in a second place. It returns the event and the rows it was built from.
func showEvent(cs []concerts.Concert, key string) (*concerts.Event, []concerts.Concert) {
	var all []concerts.Concert
	for _, c := range cs {
		if concerts.EventKey(c.LocalDay(), c.Venue, c.City) == key {
			all = append(all, c)
		}
	}
	first := findEvent(all, key)
	if first == nil {
		return nil, nil
	}
	rows := all
	if first.Status != concerts.StatusCanceled {
		rows = nil
		for _, c := range all {
			if c.Status != concerts.StatusCanceled {
				rows = append(rows, c)
			}
		}
	}
	var withLineup []concerts.Concert
	for _, c := range rows {
		if len(c.Lineup) > 0 {
			withLineup = append(withLineup, c)
		}
	}
	if len(withLineup) > 0 {
		rows = withLineup
	}
	ev := findEvent(rows, key)
	if ev == nil {
		return nil, nil
	}
	// Whatever was dropped, the show's status is the one worked out from all of it.
	ev.Status, ev.RescheduledFrom = first.Status, first.RescheduledFrom
	return ev, rows
}

func findEvent(cs []concerts.Concert, key string) *concerts.Event {
	for _, e := range concerts.GroupEvents(cs) {
		if e.EventKey == key {
			e := e
			return &e
		}
	}
	return nil
}

// nameKey is how two names are compared: under Normalize, or as written when
// Normalize empties it ("!!!" is a real name, and must not equal "???").
func nameKey(n string) string {
	if k := concerts.Normalize(n); k != "" {
		return k
	}
	return n
}

// ShowMaxListedActs is how many names the page lists before "and <n> more".
const ShowMaxListedActs = 12

type showLink struct{ URL, Label string }

type showChrome struct {
	AppStoreURL string
	InviteURL   string
	SiteURL     string
}

type showPage struct {
	showChrome
	Title        string
	Description  string
	Canonical    string
	Image        string
	Label        string
	Acts         []string // the first ShowMaxListedActs of the lineup
	More         int      // how many of the lineup are not in Acts
	ListActs     bool
	Day          string
	Time         string
	Venue        string
	Place        string
	Canceled     bool
	Links        []showLink
	Ticketmaster bool // a Ticketmaster link is shown
	Details      bool // a lineup or a Ticketmaster link is shown
}

func (h *ShowHandler) chrome() showChrome {
	base := strings.TrimRight(h.BaseURL, "/")
	return showChrome{AppStoreURL: h.AppStoreURL, InviteURL: base + "/login?ask=1", SiteURL: base + "/"}
}

var sourceNames = map[concerts.Source]string{
	concerts.SourceTicketmaster: "Ticketmaster",
	concerts.SourceOfficial:     "Official site",
	concerts.SourceSongkick:     "Songkick",
	concerts.SourceBandsintown:  "Bandsintown",
}

// billOf is the show's lineup: the union of its rows' Ticketmaster lineups in
// row order (the caller has sorted them and showEvent has dropped the rows the
// page may not use), a name once however it is spelled, a synthetic combined
// lead dropped.
func billOf(cs []concerts.Concert) []string {
	var names []string
	seen := map[string]bool{}
	for _, c := range cs {
		for _, n := range c.Lineup {
			k := nameKey(n)
			if n == "" || seen[k] {
				continue
			}
			seen[k] = true
			names = append(names, n)
		}
	}
	return concerts.DropCombinedLead(names)
}

// titleOf is the listing's own title: the first of the rows' raw event names
// that equals no name on the lineup (Ticketmaster titles an ordinary club show
// after its performer, so that one would only repeat the heading). Not
// concerts.Event.Name, which compares with whichever acts somebody's scan
// matched and so changes with who is followed.
func titleOf(cs []concerts.Concert, lineup []string) string {
	on := map[string]bool{}
	for _, l := range lineup {
		on[nameKey(l)] = true
	}
	for _, c := range cs {
		if c.EventName != "" && !on[nameKey(c.EventName)] {
			return c.EventName
		}
	}
	return ""
}

// headline is the title a link preview and the tab carry: the listing's title
// when there is one, else "<name> at <venue>", or "<first> and <n> more at
// <venue>", else "Concert at <venue>".
func headline(title string, lineup []string, venue string) string {
	if title != "" {
		return title
	}
	switch len(lineup) {
	case 0:
		return "Concert at " + venue
	case 1:
		return lineup[0] + " at " + venue
	}
	return fmt.Sprintf("%s and %d more at %s", lineup[0], len(lineup)-1, venue)
}

// pageOf lays the page out from an event and the rows showEvent built it from.
func (h *ShowHandler) pageOf(e concerts.Event, rows []concerts.Concert) showPage {
	wholeCanceled := e.Status == concerts.StatusCanceled
	lineup := billOf(rows)
	title := titleOf(rows, lineup)
	label := concerts.StatusLabel(e.Status)
	day := e.LocalDayTime()
	place := e.City
	if e.State != "" {
		place += ", " + e.State
	}
	desc := day.Format("Mon, Jan 2") + " · " + place
	if label != "" {
		desc = label + " · " + desc
	}
	base := strings.TrimRight(h.BaseURL, "/")
	p := showPage{
		showChrome:  h.chrome(),
		Title:       headline(title, lineup, e.Venue),
		Description: desc,
		Canonical:   base + "/shows/" + e.EventKey,
		Image:       base + "/og.png",
		Label:       label,
		ListActs:    len(lineup) > 1 || (title != "" && len(lineup) > 0),
		Day:         day.Format("Monday, January 2, 2006"),
		Venue:       e.Venue,
		Place:       place,
		Canceled:    wholeCanceled,
	}
	p.Acts, p.More = lineup, 0
	if len(lineup) > ShowMaxListedActs {
		p.Acts, p.More = lineup[:ShowMaxListedActs], len(lineup)-ShowMaxListedActs
	}
	// A time is shown only for a one-name lineup, and only when the stored
	// instant is on the venue's own clock: a UTC fallback or a bare day reads as
	// midnight or as the wrong hour, and a wrong time is worse than none. A
	// bill's time is one act's, which is a hint about whichever act was stored.
	if len(lineup) == 1 {
		if _, off := e.Date.Zone(); off != 0 && e.Date.Format("2006-01-02") == e.LocalDay() &&
			(e.Date.Hour() != 0 || e.Date.Minute() != 0) {
			p.Time = e.Date.Format("3:04 PM")
		}
	}
	for _, l := range e.Links {
		u, err := url.Parse(l.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			continue
		}
		name := sourceNames[l.Source]
		if name == "" {
			name = "Tickets"
		}
		if l.Source == concerts.SourceTicketmaster {
			p.Ticketmaster = true
		}
		p.Links = append(p.Links, showLink{URL: u.String(), Label: name})
	}
	p.Details = p.Ticketmaster || len(lineup) > 0
	if p.Canceled {
		for i := range p.Links {
			if len(p.Links) > 1 {
				p.Links[i].Label += " event page"
			} else {
				p.Links[i].Label = "Event page"
			}
		}
	}
	return p
}

const showCSS = `
:root{color-scheme:light dark;--bg:#fff;--fg:#16181d;--muted:#5c6370;--line:#e3e5e9;--accent:#1d6fe0}
@media (prefers-color-scheme:dark){:root{--bg:#0e0f11;--fg:#eceef2;--muted:#a0a6b2;--line:#2a2d34;--accent:#6aa5ff}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Helvetica,Arial,sans-serif}
main{max-width:34rem;margin:0 auto;padding:2rem 1.25rem 3rem}
h1{font-size:1.6rem;line-height:1.2;margin:.4rem 0 .6rem;overflow-wrap:anywhere}
.label{display:inline-block;border:1px solid var(--fg);border-radius:.4rem;padding:.1rem .55rem;font-weight:600;font-size:.9rem}
.muted{color:var(--muted)}
ul.acts{list-style:none;padding:0;margin:1rem 0;border-top:1px solid var(--line)}
ul.acts li{padding:.5rem 0;border-bottom:1px solid var(--line);overflow-wrap:anywhere}
.links{display:flex;flex-wrap:wrap;gap:.6rem;margin:1.25rem 0}
a.button{display:inline-block;padding:.65rem 1.1rem;border-radius:.5rem;background:var(--accent);color:#fff;text-decoration:none;font-weight:600}
@media (prefers-color-scheme:dark){a.button{color:#0e0f11}}
a{color:var(--accent)}
footer{margin-top:2.5rem;padding-top:1.25rem;border-top:1px solid var(--line)}
footer p{margin:.25rem 0 .75rem}
.small{font-size:.85rem}
`

var showTemplates = template.Must(template.New("pages").Parse(`
{{define "head"}}<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><meta name="theme-color" content="#0e0f11">
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<style>` + showCSS + `</style>{{end}}
{{define "invite"}}<footer>
<p>ConcertFinder finds shows by the artists you pick.</p>
<p><a class="button" href="{{.AppStoreURL}}">Get the iPhone app</a></p>
<p><a href="{{.InviteURL}}">Ask for an invite</a></p>
</footer>{{end}}
{{define "show"}}<!doctype html>
<html lang="en"><head>
<title>{{.Title}}</title>
{{template "head" .}}
<meta property="og:type" content="website">
<meta property="og:site_name" content="ConcertFinder">
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}">
<meta property="og:url" content="{{.Canonical}}">
<meta property="og:image" content="{{.Image}}">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="{{.Title}}">
<meta name="twitter:description" content="{{.Description}}">
<meta name="twitter:image" content="{{.Image}}">
</head><body><main>
{{if .Label}}<span class="label">{{.Label}}</span>{{end}}
<h1>{{.Title}}</h1>
{{if .ListActs}}<ul class="acts">{{range .Acts}}<li>{{.}}</li>{{end}}{{if .More}}<li class="muted">and {{.More}} more</li>{{end}}</ul>{{end}}
<p><strong>{{.Day}}</strong>{{if .Time}} · {{.Time}}{{end}}</p>
<p>{{.Venue}}<br><span class="muted">{{.Place}}</span></p>
{{if .Links}}<div class="links">{{range .Links}}{{if $.Canceled}}<a rel="noopener noreferrer" href="{{.URL}}">{{.Label}}</a>{{else}}<a class="button" rel="noopener noreferrer" href="{{.URL}}">{{.Label}}</a>{{end}}{{end}}</div>{{end}}
{{if .Details}}<p class="muted small">Show details from Ticketmaster.</p>{{end}}
{{template "invite" .}}
</main></body></html>{{end}}
{{define "notfound"}}<!doctype html>
<html lang="en"><head>
<title>This show isn't listed anymore</title>
{{template "head" .}}
</head><body><main>
<h1>This show isn't listed anymore</h1>
<p class="muted">It may have happened already.</p>
{{template "invite" .}}
</main></body></html>{{end}}
`))
