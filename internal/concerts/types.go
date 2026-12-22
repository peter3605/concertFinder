package concerts

import "time"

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
}
