package http

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/peterho/concertfinder/internal/affinity"
	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
)

// ConcertsHandler serves /me/concerts with stale-while-revalidate semantics.
// Requests never trigger a synchronous fan-out; they return the last
// completed snapshot immediately and enqueue a background refresh when the
// snapshot is stale or missing.
//
// Reads pass through an in-process SnapshotCache to skip the DB fetch +
// JSON assembly on repeat requests. The cache is keyed on
// (user, location, computed_at), so a new scan naturally invalidates the
// stale entry the next time it's looked up.
type ConcertsHandler struct {
	Pool               *pgxpool.Pool
	River              *river.Client[pgx.Tx]
	FallbackLocation   concerts.Location
	SnapshotStaleAfter time.Duration
	SnapshotCache      *SnapshotCache // nil = cache disabled
	// Affinity supplies the per-act "why is this in my feed" line. Read-only
	// here — the handler calls ReasonsFor, never LoadOrCompute, so a missing
	// or expired profile costs one line on a card and never a Spotify
	// fan-out on a request the frontend polls every 10s. nil disables the
	// annotation entirely.
	Affinity *affinity.Service
}

type concertsResponse struct {
	Location concerts.Location `json:"location"`
	// Count is a number of events, matching one card each — not a number of
	// artist matches, which would overcount every festival.
	Count      int              `json:"count"`
	Events     []concerts.Event `json:"events"`
	Facets     facetSet         `json:"facets"`
	ComputedAt *time.Time       `json:"computed_at,omitempty"`
	Refreshing bool             `json:"refreshing"`
	// Complete is false when the scan behind these results didn't cover
	// every artist. Surfaced so the UI can distinguish "your area is quiet"
	// from "we only got partway through" — otherwise a truncated feed is
	// indistinguishable from a genuinely empty one.
	Complete bool `json:"complete"`
	// RetryAfter is set when the shortfall was the user's daily upstream
	// quota, which only resets on the hour named here. Lets the UI say when
	// more results are expected instead of implying an imminent refresh.
	RetryAfter *time.Time `json:"retry_after,omitempty"`
	// NeedsPicks is true for an account with no Spotify identity and no
	// artist picks: there is nothing to scan, so no scan is queued and the
	// client should send the user to the picker rather than poll (CF-30).
	//
	// omitempty on purpose. The field is additive, and leaving it out when
	// false keeps every response a Spotify user already receives byte-for-byte
	// what it was, so the iOS golden fixtures do not move.
	NeedsPicks bool `json:"needs_picks,omitempty"`
	// GenreHorizon is set when the genre part of this feed is a capped
	// listing (CF-31): it holds every genre show before this venue-local day
	// ("2006-01-02") and none on or after it. Genre listings are the next
	// few hundred shows, not everything on sale, and the feed says so rather
	// than implying otherwise. Omitted when there is no genre pick or nothing
	// was cut, so other users' responses are unchanged.
	GenreHorizon string `json:"genre_horizon,omitempty"`
	// Cities is one entry per city the feed covers, present only when the
	// request carried cities= or city= (CF-B47b), so builds that know nothing
	// of cities see the response they always did.
	Cities []feedCityDTO `json:"cities,omitempty"`
}

type facetSet struct {
	Genres []facet `json:"genres"`
	Venues []facet `json:"venues"`
}

type facet struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

func (h *ConcertsHandler) Get(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	// The user's location, saved set, and subscribed set are three
	// independent reads that the response needs before it can be built.
	// Issuing them concurrently keeps this endpoint — which the frontend
	// polls every 10s during a refresh — from paying for them serially.
	var (
		loc        = h.FallbackLocation
		saved      map[string]struct{}
		subscribed map[string]struct{}
		reasons    map[string]string
		pickIDs    map[string]struct{}
		// pickState is whether this user has anything to scan; see
		// loadPickState. Read alongside the others because it gates the
		// enqueue below on every poll.
		pickState pickState
	)
	var pre sync.WaitGroup
	pre.Add(5)
	go func() {
		defer pre.Done()
		pickIDs, pickState = loadPickState(r.Context(), h.Pool, u)
	}()
	go func() {
		defer pre.Done()
		userLoc, hit, err := db.GetUserLocation(r.Context(), h.Pool, u.ID)
		if err != nil {
			slog.Warn("concerts: user location lookup failed", "err", err, "user", u.ID)
			return
		}
		if hit {
			loc = concerts.Location{
				Latitude:    userLoc.Latitude,
				Longitude:   userLoc.Longitude,
				RadiusMiles: userLoc.RadiusMiles,
			}
		}
	}()
	go func() {
		defer pre.Done()
		s, err := db.GetSavedDedupKeys(r.Context(), h.Pool, u.ID)
		if err != nil {
			slog.Warn("concerts: saved lookup failed", "err", err, "user", u.ID)
			return
		}
		saved = s
	}()
	go func() {
		defer pre.Done()
		s, err := db.GetSubscribedArtistIDs(r.Context(), h.Pool, u.ID)
		if err != nil {
			slog.Warn("concerts: subscribed lookup failed", "err", err, "user", u.ID)
			return
		}
		subscribed = s
	}()
	go func() {
		defer pre.Done()
		if h.Affinity == nil {
			return
		}
		rs, err := h.Affinity.ReasonsFor(r.Context(), u.ID)
		if err != nil {
			slog.Warn("concerts: affinity reasons lookup failed", "err", err, "user", u.ID)
			return
		}
		reasons = rs
	}()
	pre.Wait()

	sel, withCities, code := h.selectCities(r, u, loc)
	if code != 0 {
		if code == http.StatusNotFound {
			http.NotFound(w, r)
		} else {
			http.Error(w, "internal error", code)
		}
		return
	}
	for _, c := range sel {
		if !validCoords(c.Loc.Latitude, c.Loc.Longitude) {
			// Defence in depth rather than a reachable state: PUT /me/location
			// validates what it stores and config.Validate rejects a bad
			// USER_LATITUDE/USER_LONGITUDE at startup. It is here because the
			// consequence of a bad pair reaching this point is not an error — it
			// is a valid-looking location_key, a snapshot filed under it, and a
			// five-minute scan job, all of which look completely normal from the
			// outside.
			slog.Error("concerts: refusing to scan an out-of-range location",
				"user", u.ID, "lat", c.Loc.Latitude, "lng", c.Loc.Longitude)
			http.Error(w, "your saved location is invalid; set it again", http.StatusInternalServerError)
			return
		}
	}

	// Each selected city is read, judged stale and enqueued by today's rules,
	// on its own snapshot (CF-B47b). Without cities= or city= there is one,
	// home, and every step below is what it was before.
	reads := make([]*cityRead, len(sel))
	for i, c := range sel {
		cr := &cityRead{city: c, locKey: jobs.LocationKey(c.Loc)}
		if snap, hit, err := db.GetConcertSnapshot(r.Context(), h.Pool, u.ID, cr.locKey); err != nil {
			slog.Warn("concerts: snapshot read failed", "err", err, "user", u.ID)
		} else if hit {
			cr.snap = &snap
			cr.hasSnap = true
			cr.complete = snap.Complete
			cr.retryAfter = snap.RetryAfter
			cr.genreHorizon = snap.GenreHorizon
			t := snap.ComputedAt
			cr.computedAt = &t
		}
		reads[i] = cr
	}
	found := h.loadUnion(r.Context(), u.ID, reads)

	for _, cr := range reads {
		// SWR: enqueue a background scan when the snapshot is missing, older
		// than the staleness window, or known to be partial. River's uniqueness
		// (declared on ScanConcertsArgs) guarantees we don't pile up duplicate
		// jobs if the user refreshes rapidly.
		stale := !cr.hasSnap ||
			!cr.complete ||
			(cr.computedAt != nil && time.Since(*cr.computedAt) > h.SnapshotStaleAfter)

		// ...unless the last scan told us to wait. A quota-capped scan stays
		// incomplete — and therefore permanently "stale" — until the daily
		// ledger resets, so without this the 10s poll loop re-enqueues a scan
		// that cannot succeed, every 10s, for the rest of the day.
		if cr.retryAfter != nil && time.Now().Before(*cr.retryAfter) {
			stale = false
		}
		// ...or there is nothing to scan. A user with no picks and no Spotify can
		// never produce a snapshot, and a missing snapshot reads as stale, so
		// without this the 10s poll would enqueue a scan every 10s forever. An
		// unknown state (the lookup failed) also holds off; the next poll asks
		// again.
		if pickState != hasSubject {
			stale = false
		}
		if stale && h.River != nil {
			// Uniqueness is declared on ScanConcertsArgs.InsertOpts: one scan in
			// flight per (user, location). Supplying opts here would override
			// that and reopen the concurrent-scan starvation this fixed.
			if err := h.enqueueScan(r.Context(), u.ID, cr.city.Loc); err != nil {
				slog.Warn("concerts: scan enqueue failed", "err", err, "user", u.ID)
			} else {
				cr.refreshing = true
			}
		}
	}
	top := summarize(reads, withCities)

	// Facets describe the set the user is choosing *within*, so they are
	// computed before the user's own filters are applied but after the
	// past-show floor — otherwise a pill would count cards that no longer
	// exist in any view of this list.
	found = concerts.Apply(found, concerts.Filters{DateFrom: startOfUTCDay(time.Now())})
	facets := computeFacets(found)
	filtered := concerts.Apply(found, parseFilters(r))

	// Overlay per-user saved + subscribed status. Both sets are small
	// (bounded by the user's own picks) so an O(n) tag is fine; they were
	// read concurrently above.
	for i := range filtered {
		if _, ok := saved[filtered[i].DedupKey]; ok {
			filtered[i].Saved = true
		}
	}
	// Subscribed and the reason line come from the one helper the digest
	// also uses (CF-B26), so the two cannot disagree about why an artist is
	// in this user's list. A missing reason renders as nothing on both
	// clients, never as a placeholder.
	concerts.ViewerMatches{Subscribed: subscribed, Picked: pickIDs, Reasons: reasons}.Tag(filtered)

	// Group last, after filtering and tagging: an act carries its own saved
	// and subscribed flags onto the card, and an event survives a filter if
	// any of its acts does.
	events := concerts.GroupEvents(filtered)

	resp := concertsResponse{
		Location:   loc,
		Count:      len(events),
		Events:     events,
		Facets:     facets,
		ComputedAt: top.computedAt,
		Refreshing: top.refreshing,
		// A missing snapshot isn't "incomplete", it's "not built yet" —
		// that's what Refreshing communicates.
		Complete:     top.complete,
		RetryAfter:   top.retryAfter,
		NeedsPicks:   pickState == needsPicks,
		GenreHorizon: top.genreHorizon,
	}
	if withCities {
		resp.Cities = feedCities(reads)
		tagCityIDs(resp.Events, reads)
	}
	writeJSON(w, resp)
}

// feedCity is one city a feed read covers: "home", or an extra city's id.
type feedCity struct {
	ID    string
	Label string
	Loc   concerts.Location
}

// cityRead is one selected city's snapshot and what the SWR rules decided.
type cityRead struct {
	city   feedCity
	locKey string
	snap   *db.ConcertSnapshot
	// hasSnap is false for a missing snapshot, a failed read, or one whose
	// shows could not be loaded: all of them are "not built yet".
	hasSnap      bool
	complete     bool
	computedAt   *time.Time
	retryAfter   *time.Time
	genreHorizon string
	refreshing   bool
}

// selectCities resolves cities= and city= (docs/specs/cities.md, "Feed").
// With neither it is home alone and withCities is false, so the response is
// today's. A non-zero code is the status to answer with: 404 for a city that
// is not this user's, which is the same answer as one that does not exist.
func (h *ConcertsHandler) selectCities(r *http.Request, u auth.CurrentUser, home concerts.Location) ([]feedCity, bool, int) {
	q := r.URL.Query()
	homeCity := feedCity{ID: "home", Loc: home}
	// Without the full user nothing is known about the account: home only.
	full, haveFull := auth.FullUserFromContext(r.Context())
	cityOK := haveFull && citiesAvailable(full)
	if id := q.Get("city"); id != "" {
		if id == "home" {
			return []feedCity{homeCity}, true, 0
		}
		cid, err := uuid.Parse(id)
		if err != nil || !cityOK {
			return nil, true, http.StatusNotFound
		}
		c, ok, err := db.GetUserCity(r.Context(), h.Pool, u.ID, cid)
		if err != nil {
			slog.Error("concerts: city lookup failed", "err", err, "user", u.ID)
			return nil, true, http.StatusInternalServerError
		}
		if !ok {
			return nil, true, http.StatusNotFound
		}
		return []feedCity{cityToFeed(c)}, true, 0
	}
	if q.Get("cities") != "all" {
		return []feedCity{homeCity}, false, 0
	}
	out := []feedCity{homeCity}
	if cityOK {
		cs, err := db.ListUserCities(r.Context(), h.Pool, u.ID)
		if err != nil {
			slog.Error("concerts: cities lookup failed", "err", err, "user", u.ID)
			return nil, true, http.StatusInternalServerError
		}
		for _, c := range cs {
			out = append(out, cityToFeed(c))
		}
	}
	return out, true, 0
}

func cityToFeed(c db.UserCity) feedCity {
	return feedCity{ID: c.ID.String(), Label: c.Label, Loc: jobs.CityLocation(c)}
}

func (h *ConcertsHandler) enqueueScan(ctx context.Context, userID uuid.UUID, loc concerts.Location) error {
	_, err := h.River.Insert(ctx, jobs.ScanConcertsArgs{
		UserID:      userID,
		Latitude:    loc.Latitude,
		Longitude:   loc.Longitude,
		RadiusMiles: loc.RadiusMiles,
	}, nil)
	return err
}

// loadUnion assembles the shows of every selected city that has a snapshot
// as one list, through concerts.UnionSnapshots (the digest's function too).
// A union that cannot be loaded marks its cities "not built yet", which makes
// them stale and enqueues them, as a single unreadable snapshot always did.
func (h *ConcertsHandler) loadUnion(ctx context.Context, userID uuid.UUID, reads []*cityRead) []concerts.Concert {
	var (
		hit    []*cityRead
		parts  []concerts.SnapshotPart
		keys   []string
		stamps []string
		newest time.Time
	)
	for _, cr := range reads {
		if !cr.hasSnap {
			continue
		}
		hit = append(hit, cr)
		parts = append(parts, concerts.SnapshotPart{DedupKeys: cr.snap.DedupKeys, ArtistRefs: cr.snap.ArtistRefs})
		keys = append(keys, cr.locKey)
		stamps = append(stamps, cr.locKey+"@"+strconv.FormatInt(cr.snap.ComputedAt.UnixNano(), 10))
		if cr.snap.ComputedAt.After(newest) {
			newest = cr.snap.ComputedAt
		}
	}
	if len(hit) == 0 {
		return nil
	}
	fail := func() []concerts.Concert {
		for _, cr := range hit {
			cr.hasSnap = false
		}
		return nil
	}
	// Cache lookup keyed on (user, location, computed_at). A new scan bumps
	// computed_at and misses the cache; the new payload is installed on next
	// request. A union is keyed on its snapshots together, at the newest
	// computed_at: any of them being rebuilt moves that, and a city added or
	// removed changes the key.
	// Newest alone cannot tell that one city was rewritten with a time at or
	// below another's, so more than one part is keyed on each part's own
	// computed_at. A single part keeps the plain location key.
	cacheKey := strings.Join(keys, "+")
	if len(parts) > 1 {
		cacheKey = strings.Join(stamps, "+")
	}
	// Read before the rows are, so a change landing meanwhile leaves the
	// entry stored under the older number and the next read refills it.
	gen := db.ShowGeneration()
	if h.SnapshotCache != nil {
		if cs, ok := h.SnapshotCache.Get(userID, cacheKey, newest, gen); ok {
			return cs
		}
	}
	dedupKeys, refs, err := concerts.UnionSnapshots(parts)
	if err != nil {
		slog.Warn("concerts: artist refs decode failed", "err", err, "user", userID)
		return fail()
	}
	blobs, err := db.GetConcertsByDedupKeys(ctx, h.Pool, dedupKeys)
	if err != nil {
		slog.Warn("concerts: load concerts failed", "err", err, "user", userID)
		return fail()
	}
	assembled, err := concerts.AssembleByKey(dedupKeys, blobs)
	if err != nil {
		slog.Warn("concerts: assemble failed", "err", err, "user", userID)
		return fail()
	}
	// The shared rows hold no artist ID or genres; this user's come from their
	// own snapshots. Before the cache, so a hit is already overlaid, and before
	// facets, filters and the subscribe tag, all of which read them (CF-28).
	concerts.ApplyArtistRefs(assembled, refs)
	concerts.OrderUnion(assembled, len(parts))
	if h.SnapshotCache != nil {
		h.SnapshotCache.Put(userID, cacheKey, newest, gen, assembled)
	}
	return assembled
}

// feedTop is the top level of a feed over one or more cities.
type feedTop struct {
	computedAt   *time.Time
	refreshing   bool
	complete     bool
	retryAfter   *time.Time
	genreHorizon string
}

// summarize folds the cities' answers into the top level. One city, asked for
// without cities= or city=, is passed through exactly as it was. Otherwise:
// refreshing if any city is, complete only if all are (a city with no
// snapshot is "not built yet", not incomplete), retry_after the latest of the
// incomplete cities', computed_at the oldest snapshot (the feed is as fresh as
// its stalest part) and genre_horizon the earliest, since a feed holds genre
// shows only up to its shortest listing.
func summarize(reads []*cityRead, withCities bool) feedTop {
	top := feedTop{complete: true}
	for _, cr := range reads {
		top.refreshing = top.refreshing || cr.refreshing
		if cr.hasSnap && !cr.complete {
			top.complete = false
		}
		if cr.computedAt == nil { // no snapshot was read at all
			continue
		}
		if top.computedAt == nil || cr.computedAt.Before(*top.computedAt) {
			top.computedAt = cr.computedAt
		}
		if cr.genreHorizon != "" && (top.genreHorizon == "" || cr.genreHorizon < top.genreHorizon) {
			top.genreHorizon = cr.genreHorizon
		}
	}
	if !withCities {
		top.retryAfter = reads[0].retryAfter
		return top
	}
	for _, cr := range reads {
		if cr.hasSnap && !cr.complete && cr.retryAfter != nil && (top.retryAfter == nil || cr.retryAfter.After(*top.retryAfter)) {
			top.retryAfter = cr.retryAfter
		}
	}
	return top
}

// feedCityDTO is one entry of the feed's cities list. Additive-only (CFI-3).
type feedCityDTO struct {
	ID         string            `json:"id"`
	Label      string            `json:"label,omitempty"`
	Location   concerts.Location `json:"location"`
	ComputedAt *time.Time        `json:"computed_at,omitempty"`
	Refreshing bool              `json:"refreshing"`
	Complete   bool              `json:"complete"`
	RetryAfter *time.Time        `json:"retry_after,omitempty"`
}

func feedCities(reads []*cityRead) []feedCityDTO {
	out := make([]feedCityDTO, 0, len(reads))
	for _, cr := range reads {
		out = append(out, feedCityDTO{
			ID: cr.city.ID, Label: cr.city.Label, Location: cr.city.Loc,
			ComputedAt: cr.computedAt, Refreshing: cr.refreshing,
			Complete: !cr.hasSnap || cr.complete, RetryAfter: cr.retryAfter,
		})
	}
	return out
}

// tagCityIDs sets, on each event, which selected cities found it: those whose
// snapshot holds the dedup key of any of its acts.
func tagCityIDs(events []concerts.Event, reads []*cityRead) {
	sets := make([]map[string]struct{}, len(reads))
	for i, cr := range reads {
		if !cr.hasSnap {
			continue
		}
		sets[i] = make(map[string]struct{}, len(cr.snap.DedupKeys))
		for _, k := range cr.snap.DedupKeys {
			sets[i][k] = struct{}{}
		}
	}
	for e := range events {
		for i, cr := range reads {
			for _, a := range events[e].Acts {
				if _, ok := sets[i][a.DedupKey]; ok {
					events[e].CityIDs = append(events[e].CityIDs, cr.city.ID)
					break
				}
			}
		}
	}
}

// PickedReason is the feed's reason line for an artist the user picked by
// hand (docs/public-path.md §5). Defined in concerts beside ViewerMatches.
const PickedReason = concerts.PickedReason

// pickState is whether a user has anything a scan could search for.
type pickState int

const (
	// pickStateUnknown: the lookup failed, so nothing is known either way.
	pickStateUnknown pickState = iota
	// hasSubject: a Spotify identity, at least one pick, or both.
	hasSubject
	// needsPicks: no Spotify identity and no picks.
	needsPicks
)

// loadPickState returns the user's picked artist IDs (for the reason line)
// and whether they have anything to scan. A Spotify user always has a
// subject -- their profile -- whatever their picks; anyone else needs an
// artist pick or a genre pick. This is one of three places that decide "has
// nothing to scan", with FanoutScanConcertsWorker's query and
// ScanConcertsWorker.Work; all three must agree, or a genre-only user is told
// needs_picks forever, or never scanned.
func loadPickState(ctx context.Context, pool *pgxpool.Pool, u auth.CurrentUser) (map[string]struct{}, pickState) {
	picks, err := db.ListArtistPicks(ctx, pool, u.ID)
	if err != nil {
		slog.Warn("concerts: picks lookup failed", "err", err, "user", u.ID)
		if u.SpotifyUserID != "" {
			return nil, hasSubject
		}
		return nil, pickStateUnknown
	}
	ids := make(map[string]struct{}, len(picks))
	for _, p := range picks {
		ids[jobs.PickArtistID(p.AttractionID)] = struct{}{}
	}
	if u.SpotifyUserID == "" && len(picks) == 0 {
		// Genre picks are a subject too (CF-31). Asked only when nothing
		// else is, so a Spotify or artist-picks user pays no extra query.
		genres, err := db.ListGenrePicks(ctx, pool, u.ID)
		if err != nil {
			slog.Warn("concerts: genre picks lookup failed", "err", err, "user", u.ID)
			return ids, pickStateUnknown
		}
		if len(genres) == 0 {
			return ids, needsPicks
		}
	}
	return ids, hasSubject
}

// ManualRefreshMinInterval is how recently a scan must have run before the
// refresh button refuses. A scan spends real upstream quota — the caps are
// sized at roughly one full scan's worth of calls per source per day — so
// without a floor a user holding down the button burns their own allowance
// and ends the day on a partial feed.
//
// River's uniqueness already prevents two scans running at once; this is
// about the gap *between* completed scans, which uniqueness says nothing
// about.
const ManualRefreshMinInterval = 15 * time.Minute

type refreshResponse struct {
	Refreshing bool `json:"refreshing"`
	// RetryAfter is when the button becomes usable again. Set on every
	// refusal so the UI can say when rather than just no.
	RetryAfter *time.Time `json:"retry_after,omitempty"`
	// Reason distinguishes "you just refreshed" from "your daily quota is
	// spent", which need different words in front of the user.
	Reason string `json:"reason,omitempty"`
}

// Refresh handles POST /me/concerts/refresh: an explicit user request to
// rescan now, rather than waiting for the SWR staleness window or the nightly
// fanout. Deliberately bypasses the staleness check — the whole point is to
// refresh a snapshot that is not yet stale — but not the quota guard.
func (h *ConcertsHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if h.River == nil {
		http.Error(w, "background jobs disabled", http.StatusServiceUnavailable)
		return
	}
	// The same short-circuit as Get: a scan for a user with nothing to search
	// produces nothing, and spends a worker slot finding that out.
	switch _, st := loadPickState(r.Context(), h.Pool, u); st {
	case needsPicks:
		writeJSONStatus(w, http.StatusConflict, refreshResponse{Refreshing: false, Reason: "needs_picks"})
		return
	case pickStateUnknown:
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	loc := h.FallbackLocation
	if userLoc, hit, err := db.GetUserLocation(r.Context(), h.Pool, u.ID); err != nil {
		slog.Warn("refresh: user location lookup failed", "err", err, "user", u.ID)
	} else if hit {
		loc = concerts.Location{
			Latitude:    userLoc.Latitude,
			Longitude:   userLoc.Longitude,
			RadiusMiles: userLoc.RadiusMiles,
		}
	}
	sel, _, code := h.selectCities(r, u, loc)
	if code != 0 {
		if code == http.StatusNotFound {
			http.NotFound(w, r)
		} else {
			http.Error(w, "internal error", code)
		}
		return
	}
	// Same guard as Get, and for the same reason: this path enqueues the very
	// job the coordinate identifies.
	for _, c := range sel {
		if !validCoords(c.Loc.Latitude, c.Loc.Longitude) {
			slog.Error("refresh: refusing to scan an out-of-range location",
				"user", u.ID, "lat", c.Loc.Latitude, "lng", c.Loc.Longitude)
			http.Error(w, "your saved location is invalid; set it again", http.StatusInternalServerError)
			return
		}
	}

	// Each city is refused or enqueued by today's rules. 202 when any was
	// enqueued; otherwise the refusal that lifts soonest, with its reason.
	var (
		enqueued   int
		failed     bool
		soonest    *time.Time
		soonReason string
	)
	for _, c := range sel {
		var snapshot *db.ConcertSnapshot
		if snap, hit, err := db.GetConcertSnapshot(r.Context(), h.Pool, u.ID, jobs.LocationKey(c.Loc)); err != nil {
			// Leave snapshot nil and let the scan run: failing to read the
			// snapshot is no reason to refuse a refresh the user asked for.
			slog.Warn("refresh: snapshot read failed", "err", err, "user", u.ID)
		} else if hit {
			snapshot = &snap
		}
		if retryAfter, reason := refreshRefusal(snapshot, time.Now()); reason != "" {
			if soonest == nil || retryAfter.Before(*soonest) {
				soonest, soonReason = retryAfter, reason
			}
			continue
		}
		// Nil opts: uniqueness is declared on ScanConcertsArgs, and passing
		// opts here would override it. A click landing while a scan is already
		// in flight therefore dedupes into that scan and still reports
		// refreshing — which is the honest answer to "refresh now".
		if err := h.enqueueScan(r.Context(), u.ID, c.Loc); err != nil {
			slog.Warn("refresh: scan enqueue failed", "err", err, "user", u.ID)
			failed = true
			continue
		}
		enqueued++
	}
	if enqueued > 0 {
		writeJSONStatus(w, http.StatusAccepted, refreshResponse{Refreshing: true})
		return
	}
	if failed {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeRefreshRefusal(w, soonest, soonReason)
}

// refreshRefusal decides whether a manual refresh should be turned away,
// returning the instant it becomes allowed and a machine-readable reason.
// An empty reason means "go ahead".
//
// A nil snapshot — none exists, or the read failed — always proceeds: there
// is nothing to protect and the user is asking for the very thing that would
// create one.
func refreshRefusal(snap *db.ConcertSnapshot, now time.Time) (*time.Time, string) {
	if snap == nil {
		return nil, ""
	}
	// Quota exhaustion outranks recency. A capped scan cannot do better until
	// the rate ledger's UTC day rolls over, so letting the click through would
	// enqueue a job guaranteed to come back capped — and stamp another
	// complete=false snapshot on the way.
	if snap.RetryAfter != nil && now.Before(*snap.RetryAfter) {
		return snap.RetryAfter, "quota_exhausted"
	}
	if next := snap.ComputedAt.Add(ManualRefreshMinInterval); now.Before(next) {
		return &next, "too_soon"
	}
	return nil, ""
}

func writeRefreshRefusal(w http.ResponseWriter, retryAfter *time.Time, reason string) {
	writeJSONStatus(w, http.StatusTooManyRequests, refreshResponse{
		Refreshing: false,
		RetryAfter: retryAfter,
		Reason:     reason,
	})
}

func parseFilters(r *http.Request) concerts.Filters {
	q := r.URL.Query()
	f := concerts.Filters{Genre: q.Get("genre"), Venue: q.Get("venue")}
	// Absent an explicit lower bound, hide shows that have already happened.
	// Nothing else did: snapshots are rebuilt at most every few hours and the
	// janitor keeps past events for another 7 days, so last night's concert
	// sat at the top of a list headed "Upcoming concerts" until the next scan.
	// The floor is the start of the current UTC day rather than time.Now() so
	// a matinee that started a few hours ago still shows for the rest of its
	// day, and so the boundary doesn't depend on the server's timezone.
	f.DateFrom = startOfUTCDay(time.Now())
	if v := q.Get("date_from"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			f.DateFrom = t
		}
	}
	if v := q.Get("date_to"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			f.DateTo = t.Add(24*time.Hour - time.Second)
		}
	}
	switch q.Get("weekday") {
	case "weekday":
		f.Weekday = concerts.WeekdayWeekday
	case "weekend":
		f.Weekday = concerts.WeekdayWeekend
	default:
		f.Weekday = concerts.WeekdayAll
	}
	return f
}

func startOfUTCDay(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

// computeFacets counts *events*, not concerts. The list renders one card
// per event, so a genre pill has to count the cards that clicking it
// leaves behind: a festival where the user matched six rock acts is one
// rock card, not six. Each bucket therefore collects distinct event keys
// and reports how many it holds.
func computeFacets(cs []concerts.Concert) facetSet {
	genreEvents := map[string]map[string]struct{}{}
	// Venues are bucketed by their normalized form — the same key
	// concerts.Apply filters on — so a room that two sources spell
	// differently ("9:30 CLUB" / "9:30 Club") is one facet with one honest
	// count. spellings tracks the raw variants so we can show a real name
	// rather than the normalized slug.
	venueEvents := map[string]map[string]struct{}{}
	spellings := map[string]map[string]int{}
	for _, c := range cs {
		ek := concerts.EventKey(c.LocalDay(), c.Venue, c.City)
		seen := map[string]bool{}
		for _, g := range c.Artist.Genres {
			if seen[g] {
				continue
			}
			seen[g] = true
			addEvent(genreEvents, g, ek)
		}
		if raw := strings.TrimSpace(c.Venue); raw != "" {
			key := concerts.Normalize(raw)
			addEvent(venueEvents, key, ek)
			if spellings[key] == nil {
				spellings[key] = map[string]int{}
			}
			spellings[key][raw]++
		}
	}

	genres := make([]facet, 0, len(genreEvents))
	for g, evs := range genreEvents {
		genres = append(genres, facet{Value: g, Count: len(evs)})
	}
	sortFacets(genres)

	venues := make([]facet, 0, len(venueEvents))
	for key, evs := range venueEvents {
		venues = append(venues, facet{Value: pickSpelling(spellings[key]), Count: len(evs)})
	}
	sortFacets(venues)

	return facetSet{Genres: genres, Venues: venues}
}

func addEvent(buckets map[string]map[string]struct{}, bucket, eventKey string) {
	if buckets[bucket] == nil {
		buckets[bucket] = map[string]struct{}{}
	}
	buckets[bucket][eventKey] = struct{}{}
}

// sortFacets orders by descending count, then value, so the list is stable
// across requests with identical data.
func sortFacets(f []facet) {
	sort.Slice(f, func(i, j int) bool {
		if f[i].Count != f[j].Count {
			return f[i].Count > f[j].Count
		}
		return f[i].Value < f[j].Value
	})
}

// pickSpelling chooses the display name for a venue bucket: the most common
// raw spelling, ties broken alphabetically so the label doesn't flicker
// between requests.
func pickSpelling(variants map[string]int) string {
	best, bestN := "", -1
	for raw, n := range variants {
		if n > bestN || (n == bestN && raw < best) {
			best, bestN = raw, n
		}
	}
	return best
}
