package concerts

import (
	"sort"
	"time"

	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// Source identifies where a ticket link came from. Ordering matters — smaller
// values sort earlier (design §6).
type Source string

const (
	SourceOfficial     Source = "official" // Phase 2
	SourceTicketmaster Source = "ticketmaster"
	// SourceSongkick is no longer produced: Songkick stopped accepting API
	// keys and answered 401 to every request (CF-B40). Like Bandsintown's,
	// the constant stays for links already stored in concerts.data.
	SourceSongkick Source = "songkick"
	// SourceBandsintown is no longer produced: the public API returned an
	// AWS "explicit deny" 403 on every request and the partnership request
	// went unanswered. The constant stays because rows written before the
	// removal still carry these links, and they remain valid URLs to real
	// shows until the janitor prunes them.
	SourceBandsintown Source = "bandsintown"
)

// sourcePriority: lower is higher priority.
var sourcePriority = map[Source]int{
	SourceOfficial:     1,
	SourceTicketmaster: 2,
	SourceBandsintown:  3,
	SourceSongkick:     4,
}

// unknownSourcePriority sorts a link whose source isn't in the table *last*.
// A bare map lookup yields 0 for a miss, which is a higher priority than
// anything real — so dropping a source from the table would promote its
// legacy links above Ticketmaster rather than demoting them.
const unknownSourcePriority = 1 << 10

func priorityOf(s Source) int {
	if p, ok := sourcePriority[s]; ok {
		return p
	}
	return unknownSourcePriority
}

// TicketLink is one purchase URL surfaced to the user.
type TicketLink struct {
	Source Source `json:"source"`
	URL    string `json:"url"`
}

// ArtistRef is the artist identity carried through dedup.
type ArtistRef struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Genres []string `json:"genres,omitempty"`
}

// Act is one of the user's artists appearing at an Event. It keeps the
// artist's own DedupKey, because saves and subscriptions stay keyed per
// artist even after the artists are grouped onto one card — see Event.
type Act struct {
	Artist   ArtistRef `json:"artist"`
	DedupKey string    `json:"dedup_key"`
	// Saved and Subscribed are per-user, per-request tags applied by the
	// HTTP handler, mirroring the fields they replace on Concert.
	Saved      bool `json:"saved,omitempty"`
	Subscribed bool `json:"subscribed,omitempty"`
	// Reason is the one-line "why is this artist in my feed" string, applied
	// per request from the user's affinity profile exactly like Saved and
	// Subscribed. Never persisted: the profile has a 24h TTL of its own and a
	// reason baked into a snapshot would outlive the signal it describes.
	Reason string `json:"reason,omitempty"`
	// Billing is "headliner", "support", or "" for unknown -- and unknown is
	// the honest common case. See billing.go: this is inferred from position
	// in Ticketmaster's attraction array, which Ticketmaster does not promise
	// is billing order, and no other source supplies one at all.
	Billing string `json:"billing,omitempty"`
	// Status is "canceled", "postponed", "rescheduled" or absent (normal): this
	// act's own row's status (CF-B43). Never an input to DedupKey or EventKey.
	Status string `json:"status,omitempty"`
	// RescheduledFrom is the venue day the viewer first saved, set on the saved
	// list only, when their save followed the show to a new date.
	RescheduledFrom string `json:"rescheduled_from,omitempty"`
}

// Event is one show — a single (date, venue, city) — carrying every artist
// from the user's profile playing it. Festivals and bills where the user
// matched the headliner and the opener used to emit one Concert row per
// artist, so a single festival could fill most of a screen with what is
// really one thing the user can attend once.
//
// Grouping happens here, at assembly time, and deliberately NOT in
// DedupKey: concerts.dedup_key is the primary key of the `concerts` table
// and half of user_saved_concerts' primary key, so folding the artist out
// of it would orphan every existing save and erase the per-artist rows the
// subscribe control and genre facets are built on.
type Event struct {
	EventKey string `json:"event_key"`
	// Date is the earliest act's start time. Acts at one festival have
	// their own set times, so this is a representative instant for sorting
	// and month-grouping, not a claim about when any given act plays.
	Date time.Time `json:"date"`
	// LocalDate is the venue's calendar day, shared by every act here --
	// it is half of EventKey, so acts that disagreed about it would not
	// have grouped. See Concert.LocalDate.
	LocalDate string       `json:"local_date,omitempty"`
	Venue     string       `json:"venue"`
	City      string       `json:"city"`
	State     string       `json:"state,omitempty"`
	Country   string       `json:"country,omitempty"`
	Latitude  float64      `json:"latitude,omitempty"`
	Longitude float64      `json:"longitude,omitempty"`
	Acts      []Act        `json:"acts"`
	Links     []TicketLink `json:"links"`
	// Name is the promoter's title for the night -- a festival or a tour,
	// e.g. "The R&B Tour - Starring Usher Raymond & Chris Brown".
	//
	// Empty when it would only repeat an act's name, which is what
	// Ticketmaster titles an ordinary club show. GroupEvents does that
	// clearing so the rule lives in one place instead of in each client.
	Name string `json:"name,omitempty"`
	// IsFestival is Ticketmaster's own classification, not a guess from the
	// name. Sparse: false means "not marked", not "definitely not one".
	IsFestival bool `json:"is_festival,omitempty"`
	// Status is the most alive status among the acts (MoreAlive), so one
	// canceled show in a building does not cancel another there that night:
	// the card says canceled only when every act on it is. RescheduledFrom is
	// set only when every act carries the same one. A mixed event's label sits
	// on its acts (CF-B43).
	Status          string `json:"status,omitempty"`
	RescheduledFrom string `json:"rescheduled_from,omitempty"`
	// Sales is when tickets go on sale, merged over the acts (mergeSales); nil
	// when nothing is known. Acts do not carry it (CF-B44).
	Sales *Sales `json:"sales,omitempty"`
	// CityIDs names which of the selected cities found this event ("home" or
	// a city's id), set only on a feed asked for with cities= or city=
	// (CF-B47b), so every other response is unchanged.
	CityIDs []string `json:"city_ids,omitempty"`
}

// Concert is the canonical shape returned to the frontend. One row per
// deduped (artist, date, venue, city).
type Concert struct {
	Artist ArtistRef `json:"artist"`
	Date   time.Time `json:"date"`
	// LocalDate is the calendar day at the venue, "2006-01-02", and is what
	// DedupKey is built from. Date is the instant, which is a different
	// question: a 20:00 Pacific show is on the 15th locally and the 16th in
	// UTC, and it is the local answer that identifies the show.
	//
	// Additive on /api/me/* responses, so safe for iOS builds already
	// shipped -- they ignore it and keep rendering Date.
	LocalDate string       `json:"local_date,omitempty"`
	Venue     string       `json:"venue"`
	City      string       `json:"city"`
	State     string       `json:"state,omitempty"`
	Country   string       `json:"country,omitempty"`
	Latitude  float64      `json:"latitude,omitempty"`
	Longitude float64      `json:"longitude,omitempty"`
	Links     []TicketLink `json:"links"`
	DedupKey  string       `json:"dedup_key"`
	// Saved is a per-user, per-request tag added by the HTTP handler; it is
	// never persisted in the snapshot. omitempty keeps snapshot JSON clean.
	Saved bool `json:"saved,omitempty"`
	// Subscribed mirrors Saved but for the user's per-artist subscription
	// list (drives the "notify me instantly for this artist" feature).
	Subscribed bool `json:"subscribed,omitempty"`
	// Reason mirrors Saved: a per-request tag lifted onto the Act by
	// GroupEvents. See Act.Reason.
	Reason string `json:"reason,omitempty"`
	// EventName, IsFestival and Billing are carried per row because the
	// snapshot persists Concerts, not Events; GroupEvents lifts them onto the
	// Event and its Acts at assembly time.
	EventName  string `json:"event_name,omitempty"`
	IsFestival bool   `json:"is_festival,omitempty"`
	Billing    string `json:"billing,omitempty"`
	// Status is what Ticketmaster says about the show (StatusCanceled,
	// StatusPostponed, StatusRescheduled), absent when normal. It lives in the
	// shared row: it is a fact about the event, not about a viewer (CFI-1).
	Status string `json:"status,omitempty"`
	// RescheduledFrom is applied per request from the viewer's own save; it is
	// never written to the shared row.
	RescheduledFrom string `json:"rescheduled_from,omitempty"`
	// Sales is when tickets go on sale (CF-B44). It lives in the shared row,
	// like Status, and reaches a response on the Event.
	Sales *Sales `json:"sales,omitempty"`

	// AsOf is when Ticketmaster answered with the newest listing merged into
	// this concert; zero for one that has none (the fallback chain). EventIDs
	// are the Ticketmaster event IDs merged into it. Both are stored in their
	// own columns and appear in no response and no row body.
	AsOf     time.Time `json:"-"`
	EventIDs []string  `json:"-"`
	// Lineup is the attraction names of the Ticketmaster listings merged into
	// this concert, in Ticketmaster's order, seat packages already dropped. It is
	// the only place the public share page takes artist names from: Artist.Name
	// is the profile's spelling for a Spotify user's scan (CFI-1). Stored in its
	// own column (tm_lineup), never in the row body, so a body cannot carry it
	// into any response.
	Lineup []string `json:"-"`
	// voted records that Status came from a Ticketmaster listing. Only those
	// vote when listings merge, so a fallback listing (always "normal" because
	// it knows nothing) cannot outvote a canceled one.
	voted bool
	// votes is the newest Ticketmaster answer per event ID merged into this
	// concert, which Status is the most alive of and Sales is merged from. Only
	// the Merger writes it.
	votes map[string]vote
}

// The statuses a show can carry, spelled as Ticketmaster's package spells them.
const (
	StatusCanceled    = ticketmaster.StatusCanceled
	StatusPostponed   = ticketmaster.StatusPostponed
	StatusRescheduled = ticketmaster.StatusRescheduled
)

// aliveness ranks a status from most alive (0) to least. Anything unrecognised
// ranks as normal, the safe reading.
func aliveness(s string) int {
	switch s {
	case StatusRescheduled:
		return 1
	case StatusPostponed:
		return 2
	case StatusCanceled:
		return 3
	}
	return 0
}

// MoreAlive returns the more alive of two statuses: normal, then rescheduled,
// postponed, canceled. It is symmetric and associative, so merging listings
// gives the same result in any order.
func MoreAlive(a, b string) string {
	if aliveness(b) < aliveness(a) {
		return b
	}
	return a
}

// mergeNames returns the union of two name lists in first-seen order (a is
// Ticketmaster's order, b adds what it lacks), never aliasing either. Names
// are compared exactly: the page folds spelling variants with Normalize.
func mergeNames(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, n := range list {
			if n == "" {
				continue
			}
			if _, ok := seen[n]; ok {
				continue
			}
			seen[n] = struct{}{}
			out = append(out, n)
		}
	}
	return out
}

// lineupNames is the names of a listing's attractions, in its order.
func lineupNames(lineup []ticketmaster.Attraction) []string {
	var out []string
	for _, a := range lineup {
		if a.Name != "" {
			out = append(out, a.Name)
		}
	}
	return mergeNames(out, nil)
}

// mergeIDs returns the sorted union of two ID lists, never aliasing either.
func mergeIDs(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, id := range list {
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// StatusLabel is the word people read for a status, the same on every surface:
// "Canceled", "Postponed", "Rescheduled", and "" for a show with none and for a
// value nobody recognises (CF-B43).
func StatusLabel(status string) string {
	switch status {
	case StatusCanceled:
		return "Canceled"
	case StatusPostponed:
		return "Postponed"
	case StatusRescheduled:
		return "Rescheduled"
	}
	return ""
}

// vote is what one Ticketmaster listing of an event said, and when.
type vote struct {
	status string
	asOf   time.Time
	sales  *Sales
}

// recordVote adds a Ticketmaster listing's answer and recomputes Status and
// Sales. Per
// event ID the newest answer stands (the more alive one on a tie, so the
// result is the same in any order); across IDs the most alive wins. A listing
// that is not Ticketmaster's votes on nothing. A concert that is itself the
// result of a merge brings its per-ID votes, not just its one Status, so
// merging merged shows gives what merging the raw listings once would.
func (c *Concert) recordVote(from Concert) {
	if !from.voted {
		return
	}
	if c.votes == nil {
		c.votes = map[string]vote{}
	}
	if len(from.votes) > 0 {
		for id, v := range from.votes {
			c.takeVote(id, v)
		}
	} else {
		ids := from.EventIDs
		if len(ids) == 0 {
			ids = []string{"#" + from.DedupKey} // no ID to tell copies apart by
		}
		for _, id := range ids {
			c.takeVote(id, vote{from.Status, from.AsOf, from.Sales})
		}
	}
	status := ""
	first := true
	sources := make([]saleSource, 0, len(c.votes))
	for _, v := range c.votes {
		sources = append(sources, saleSource{v.status, v.sales})
		if first {
			status, first = v.status, false
		} else {
			status = MoreAlive(status, v.status)
		}
	}
	c.Status, c.Sales, c.voted = status, mergeSales(sources), true
}

// takeVote keeps the newest answer about one event ID, the more alive one on a
// tie, and between two of those a fixed choice of what they say about sales.
func (c *Concert) takeVote(id string, v vote) {
	cur, ok := c.votes[id]
	switch {
	case !ok, v.asOf.After(cur.asOf):
		c.votes[id] = v
	case v.asOf.Equal(cur.asOf):
		a, b := aliveness(v.status), aliveness(cur.status)
		if a < b || (a == b && salesOrder(v.sales) < salesOrder(cur.sales)) {
			c.votes[id] = v
		}
	}
}
