package concerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/rate"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// errRateCapped marks a source that was skipped because the user's daily
// quota for it is spent. Distinct from "returned no events" on purpose: an
// empty result from a capped source must not be read as evidence that the
// artist has no shows, because that would escalate the artist into the far
// more expensive Phase 2 fallback chain (MusicBrainz at 1 req/sec, robots
// fetches, page scraping, Nominatim) for no reason.
var errRateCapped = errors.New("concerts: per-user rate cap reached")

// NegativeResolutionTTL is how long a "Ticketmaster has no attraction for
// this artist" result stays trusted. Resolution requires an exact
// case-insensitive name match, so artists whose TM spelling differs from
// Spotify's ("Tyler, The Creator") resolve to nothing — and artists simply
// sign to TM later. Without a TTL either case is a permanent exclusion.
const NegativeResolutionTTL = 30 * 24 * time.Hour

// Location is the search origin (design §10.1: hardcoded in Phase 1).
type Location struct {
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	RadiusMiles int     `json:"radius_miles"`
}

// Fallbacker is the small-artist coverage escalation from design §5.4.
// Implemented by internal/fallback.Chain. Nil-safe: if unset, the fallback
// stage is skipped entirely.
type Fallbacker interface {
	FindEvents(ctx context.Context, artist Target, loc Location) []Concert
}

// SearchDeps holds the wired-up clients + DB pool for the fan-out.
//
// Per-user daily quota (design §8.3) is not a field here: it rides on the
// context as a set of pre-charged reservations that the scan worker takes
// out before calling in. See internal/rate.
type SearchDeps struct {
	Pool *pgxpool.Pool
	TM   *ticketmaster.Client
	// CacheTTL is how long a cached per-artist upstream response is trusted.
	// Zero means DefaultCacheTTL.
	CacheTTL         time.Duration
	Parallelism      int        // §8.1 = 10
	Fallback         Fallbacker // nil = Phase 1 behavior (no fallback)
	MinFallbackScore float64    // artists with Score < this bypass the fallback
	// FallbackBudget caps the wall-clock time *all* fallback work in one
	// scan may consume, across every artist. It exists because the chain's
	// external lookups are globally serialized at 1 req/sec (MusicBrainz,
	// Nominatim), so their cost scales with the number of escalating
	// artists and not with parallelism: measured at ~250s of MusicBrainz
	// plus ~86s of Nominatim on a 200-artist profile, against a 300s
	// ScanBudget. Unbounded, the fallback alone can consume the entire
	// scan and starve the Ticketmaster fan-out.
	//
	// Zero means DefaultFallbackBudget. Negative disables the fallback.
	FallbackBudget time.Duration
	// FallbackGate rations the process-wide fallback slot across concurrent
	// scans. Must be the *same* gate for every scan in the process to mean
	// anything. Nil = no gating (every scan may use the fallback).
	FallbackGate *FallbackGate
	// Failed, when set, collects the IDs of targets whose Ticketmaster lookup
	// failed or came back partial. Such a scan is still complete (marking it
	// incomplete would be the rescan loop described in Search), so this is how
	// a caller learns an artist was not searched in full. One collector per
	// scan: it is goroutine-safe but never reset.
	Failed *FailedTargets
}

// FailedTargets is a goroutine-safe set of target IDs. The zero value is not
// usable; a nil *FailedTargets accepts and forgets everything.
type FailedTargets struct {
	mu  sync.Mutex
	ids map[string]struct{}
}

func NewFailedTargets() *FailedTargets { return &FailedTargets{ids: map[string]struct{}{}} }

func (f *FailedTargets) add(id string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.ids[id] = struct{}{}
	f.mu.Unlock()
}

// IDs returns the collected IDs, sorted.
func (f *FailedTargets) IDs() []string {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0, len(f.ids))
	for id := range f.ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// DefaultCacheTTL is how long a cached per-artist upstream response stays
// trusted. Design §7.3 originally said 4 hours, which turned out to be the
// binding constraint on coverage rather than a freshness choice: a scan
// covers spotify.MaxScoredArtists (200) artists, so once the cache lapses a full
// scan needs ~200 fresh Ticketmaster calls against a 250/day per-user cap.
// At 4h the cache expired several times a day and every expiry cost a fresh
// call, so scans routinely ran out of quota partway and returned a fraction
// of the user's shows.
//
// 12h means at most one quota-spending scan per half-day, with every SWR
// refresh in between served from cache. Event listings do not churn on an
// hourly basis, so this trades no freshness anyone can perceive for
// coverage everyone can.
const DefaultCacheTTL = 12 * time.Hour

// DefaultFallbackBudget is the fallback's share of a scan when unset. Sized
// well under ScanBudget so Ticketmaster — the source that produces most
// results — always finishes.
//
// Raised from 60s after Bandsintown was removed. At 60s a measured 200-artist
// scan logged "fallback budget exhausted" with artists_not_escalated=34: a
// sixth of the profile got no secondary lookup at all. That was tolerable
// while BIT was a second primary and the fallback was a third chance; with
// Ticketmaster as the only primary it means those artists are simply absent
// from the feed, and silently — budget exhaustion is deliberately not counted
// as incompleteness, so the scan still reports complete.
//
// 120s buys ~54 more lookups at the resolvers' 1.1s turnstile. The scan that
// produced that measurement ran 2 minutes against a 5-minute ScanBudget, so
// the extra minute fits with room left for the TM fan-out.
const DefaultFallbackBudget = 120 * time.Second

// FallbackAdmissionWait is how long a scan will wait for the process-wide
// fallback slot before giving up on the fallback for this run. Short on
// purpose: the holder typically keeps the slot for a full budget, so a long
// wait would just burn this scan's own ScanBudget doing nothing. A few
// seconds is enough to absorb the case where the holder is about to finish.
const FallbackAdmissionWait = 5 * time.Second

// FallbackGate admits a bounded number of scans to the fallback chain at
// once, process-wide.
//
// It exists because the fallback's cost is not per-scan: MusicBrainz and
// Nominatim are each rationed by a single process-global 1 req/sec
// turnstile shared by every scan, while the fallback *budget* is per-scan
// wall-clock. Without a gate, N concurrent scans each believe they have a
// full budget but split one turnstile N ways — a scan that resolves ~55
// artists alone resolves ~11 when five run together. Nothing errors; the
// small-artist coverage just quietly thins out as users are added.
//
// Rationing admission instead of letting everyone in concentrates the same
// total throughput into scans that can actually use it. A scan that isn't
// admitted skips the fallback outright rather than crawling through it, and
// says so in the logs. Because resolver results are cached in Postgres
// (mb_url_cache, venue_geo_cache) and scans repeat nightly, coverage still
// accrues across runs.
//
// A nil *FallbackGate admits everyone, which is what tests and
// single-scan deployments want.
type FallbackGate struct {
	slots chan struct{}
}

// NewFallbackGate builds a gate admitting n concurrent scans. n <= 0 means
// unlimited (no gating). One is the meaningful default: the turnstiles
// serialize anyway, so a second admitted scan buys throughput for neither.
func NewFallbackGate(n int) *FallbackGate {
	if n <= 0 {
		return nil
	}
	return &FallbackGate{slots: make(chan struct{}, n)}
}

// Acquire tries to claim a slot, waiting at most `wait`. A wait of zero or
// less means "take it only if it's free right now". Returns whether
// admission was granted and a release function that is always safe to call
// — including when admission was refused, and more than once.
func (g *FallbackGate) Acquire(ctx context.Context, wait time.Duration) (bool, func()) {
	if g == nil {
		return true, func() {}
	}
	refused := func() (bool, func()) { return false, func() {} }
	admitted := func() (bool, func()) {
		var once sync.Once
		return true, func() { once.Do(func() { <-g.slots }) }
	}
	if err := ctx.Err(); err != nil {
		return refused()
	}
	if wait <= 0 {
		// Non-blocking. Note this cannot be folded into the timed path with
		// a nil timer channel: a nil channel blocks forever in select, which
		// turns "don't wait" into "wait indefinitely".
		select {
		case g.slots <- struct{}{}:
			return admitted()
		default:
			return refused()
		}
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case g.slots <- struct{}{}:
		return admitted()
	case <-ctx.Done():
		return refused()
	case <-t.C:
		return refused()
	}
}

// fallbackStats counts what the escalation actually did over one scan.
//
// It exists because "the fallback ran and found nothing" and "the fallback
// never ran at all" are the same observation everywhere else in the system:
// both present as artists with no shows, no error is raised, and the only
// trace of the difference is whether rows appeared in tables nobody reads.
// That ambiguity is what let a Tier B resolver answering 422 to every single
// request go unnoticed from 2026-09-02 to 2026-09-14 — eleven nightly scans,
// every one of them logging nothing worse than a per-artist warning lost
// among two hundred others.
//
// eligible > 0 with attempted == 0 is the dead-chain shape; attempted > 0
// with produced == 0 is a chain that is running and finding nothing, which
// is a normal night on a profile of well-covered artists.
type fallbackStats struct {
	eligible  atomic.Int64 // passed the escalation gate in searchOne
	attempted atomic.Int64 // actually entered the chain
	produced  atomic.Int64 // came back holding at least one concert
	skipped   atomic.Int64 // eligible, but the budget or the gate was gone
}

// resolveFallbackBudget maps a configured budget onto an effective one:
// zero means "unset, use the default", negative means "disabled".
func resolveFallbackBudget(configured time.Duration) time.Duration {
	if configured == 0 {
		return DefaultFallbackBudget
	}
	return configured
}

// fallbackContext derives the scan-wide fallback deadline. A non-positive
// budget yields an already-cancelled context, which every escalation site
// treats as "no budget left" — so disabling the fallback needs no separate
// branch at the call sites.
func fallbackContext(ctx context.Context, budget time.Duration) (context.Context, context.CancelFunc) {
	if budget <= 0 {
		fbCtx, cancel := context.WithCancel(ctx)
		cancel()
		return fbCtx, cancel
	}
	return context.WithTimeout(ctx, budget)
}

// IncompleteError reports that a search finished without covering every
// artist. Callers get the partial results alongside it and decide what to
// do — the scan worker persists them but marks the snapshot incomplete so
// the SWR handler keeps asking for a refresh instead of trusting a
// half-empty result for the full staleness window.
type IncompleteError struct {
	// SkippedArtists never ran, or bailed out when the budget expired.
	SkippedArtists int
	// TotalArtists is the size of the input set, for context in logs.
	TotalArtists int
	// RateCapped is set when at least one upstream source ran out of the
	// user's daily quota partway through.
	RateCapped bool
	// Cause is the context error when the budget expired, else nil.
	Cause error
}

func (e *IncompleteError) Error() string {
	return fmt.Sprintf("concerts: incomplete scan (%d/%d artists skipped, rate_capped=%v)",
		e.SkippedArtists, e.TotalArtists, e.RateCapped)
}

func (e *IncompleteError) Unwrap() error { return e.Cause }

// Search fans out to Ticketmaster for each artist, respects ctx, and returns
// deduped concerts sorted by date.
//
// A non-nil error does NOT mean the returned slice is unusable: on an
// *IncompleteError the results gathered so far come back too. Only a caller
// that needs completeness (the snapshot writer) should act on the error.
func Search(ctx context.Context, d SearchDeps, artists []Target, loc Location) ([]Concert, error) {
	if d.Parallelism <= 0 {
		d.Parallelism = 10
	}
	if d.CacheTTL == 0 {
		d.CacheTTL = DefaultCacheTTL
	}

	// Drop unusable entries up front so the skipped/total accounting below
	// describes real work rather than input noise.
	usable := make([]Target, 0, len(artists))
	for _, a := range artists {
		if a.ID == "" || a.Name == "" {
			continue
		}
		usable = append(usable, a)
	}

	// One deadline shared by every artist's fallback work, so the cap is on
	// the scan's total fallback spend rather than per-artist (200 artists ×
	// a per-artist limit would be no cap at all). Ticketmaster keeps the full ctx.
	budget := resolveFallbackBudget(d.FallbackBudget)

	// Claim the process-wide fallback slot. Unadmitted scans skip the
	// fallback rather than share a turnstile that gives them a fraction of
	// the throughput their budget implies.
	admitted := true
	if budget > 0 && d.Fallback != nil {
		var release func()
		admitted, release = d.FallbackGate.Acquire(ctx, FallbackAdmissionWait)
		defer release()
		if !admitted {
			budget = -1 // disables the fallback for this scan
		}
	}

	fallbackCtx, cancelFallback := fallbackContext(ctx, budget)
	defer cancelFallback()

	m := NewMerger()
	sem := make(chan struct{}, d.Parallelism)
	var skipped atomic.Int64
	var fbStats fallbackStats
	var wg sync.WaitGroup

	for _, a := range usable {
		a := a
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				// Budget expired before this artist got a slot. This is the
				// case that used to vanish silently and leave a partial
				// snapshot looking complete.
				skipped.Add(1)
				return
			}
			defer func() { <-sem }()

			batch, err := searchOne(ctx, fallbackCtx, d, a, loc, &fbStats)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					skipped.Add(1)
				} else {
					slog.Warn("artist search failed", "artist", a.Name, "err", err)
				}
				return
			}
			for _, c := range batch {
				m.Add(c)
			}
		}()
	}
	wg.Wait()

	out := m.All()
	nSkipped := int(skipped.Load())
	// Ticketmaster only. A secondary source running short would be logged
	// rather than treated as incompleteness, as the fallback's coverage is
	// below (CF-B30; see rate.Reservations.PrimaryExhausted).
	capped := rate.FromContext(ctx).PrimaryExhausted()

	// Falling short on fallback coverage is expected on a cold profile and is
	// deliberately NOT an incompleteness signal. The fallback is best-effort
	// enrichment for artists the primary sources missed; marking the scan
	// incomplete would set complete=false on essentially every cold scan,
	// which the SWR handler reads as "always stale" — an endless rescan loop
	// that spends more budget to again run out of budget.
	//
	// It does get logged, and the two causes are named separately: "the
	// budget ran out" is a tuning signal, while "another scan held the slot"
	// is a concurrency signal that means this deployment is running more
	// simultaneous scans than the shared 1 req/sec turnstiles can feed.
	// One line per scan saying what the escalation did, emitted whether or
	// not anything went wrong. A conditional summary would have stayed silent
	// through the whole outage above: nothing was skipped and no budget ran
	// out, the chain simply resolved nothing, two hundred times a night.
	if d.Fallback != nil {
		slog.Info("fallback summary",
			"eligible", fbStats.eligible.Load(),
			"attempted", fbStats.attempted.Load(),
			"produced_events", fbStats.produced.Load(),
			"skipped_no_budget", fbStats.skipped.Load(),
			"total_artists", len(usable),
		)
	}

	if n := int(fbStats.skipped.Load()); n > 0 {
		if !admitted {
			slog.Info("fallback skipped: another scan holds the process-wide slot",
				"artists_not_escalated", n,
				"total_artists", len(usable),
			)
		} else {
			slog.Info("fallback budget exhausted",
				"artists_not_escalated", n,
				"total_artists", len(usable),
				"budget", budget,
			)
		}
	}

	if nSkipped > 0 || capped {
		return out, &IncompleteError{
			SkippedArtists: nSkipped,
			TotalArtists:   len(usable),
			RateCapped:     capped,
			Cause:          ctx.Err(),
		}
	}
	return out, nil
}

// searchOne resolves + queries Ticketmaster for one artist, escalating to the
// fallback chain when TM has nothing. Returns a context error when the artist
// could not be covered because the scan budget expired; a source failure (a TM
// 5xx) is logged and folded into a partial result rather than failing the
// artist.
//
// fallbackCtx is the scan-wide fallback deadline (see SearchDeps.FallbackBudget);
// it is a child of ctx, so it is never the longer-lived of the two.
// fs accumulates what the escalation did for this artist; see fallbackStats.
func searchOne(ctx, fallbackCtx context.Context, d SearchDeps, a Target, loc Location, fs *fallbackStats) ([]Concert, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// A target that already names its attraction needs no resolution, and
	// artist_resolutions (keyed by profile artist ID) has nothing to say
	// about it.
	var (
		resolution db.ArtistResolution
		hit        bool
		err        error
	)
	if a.AttractionID != "" {
		resolution, hit = db.ArtistResolution{TicketmasterAttractionID: a.AttractionID}, true
	} else {
		resolution, hit, err = db.GetArtistResolution(ctx, d.Pool, a.ID)
		if err != nil {
			slog.Warn("resolution lookup failed", "artist", a.Name, "err", err)
		}
	}

	// Resolve against TM when we've never looked this artist up, or when a
	// previous negative result has aged past NegativeResolutionTTL.
	if needsTMResolution(resolution, hit) {
		// Resolution is the loudest part of a scan for a new user — up to
		// one call per artist — so it spends quota like any other TM call.
		// Leaving it uncounted made RATE_CAP_TM_PER_USER_DAILY unenforceable
		// against exactly the traffic it exists to bound.
		if !rate.Allow(ctx, rate.SourceTicketmaster) {
			return nil, nil
		}
		attractionID, err := d.TM.ResolveAttraction(ctx, a.Name)
		if err != nil {
			// Only the scan's own end is not this artist's failure. The
			// client's timeout also matches context.DeadlineExceeded, so the
			// error alone cannot tell them apart (CF-B42).
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			slog.Warn("TM resolve failed", "artist", a.Name, "err", err)
			d.Failed.add(a.ID)
			// Continue without TM this round; skip persisting so we retry later.
		} else {
			resolution = db.ArtistResolution{
				SpotifyArtistID:          a.ID,
				TicketmasterAttractionID: attractionID,
			}
			if err := db.UpsertArtistResolution(ctx, d.Pool, resolution); err != nil {
				slog.Warn("resolution save failed", "artist", a.Name, "err", err)
			}
		}
	}

	// Ticketmaster is the only primary source. capped records that TM was
	// skipped for quota rather than genuinely returning nothing, which gates
	// the fallback escalation below.
	var (
		tmEvents []ticketmaster.Event
		capped   bool
	)
	if resolution.TicketmasterAttractionID != "" {
		evs, err := loadOrFetchTM(ctx, d, a.ID, resolution.TicketmasterAttractionID, loc)
		switch {
		case err == nil:
			tmEvents = evs
		case errors.Is(err, errRateCapped):
			capped = true
		case ctx.Err() != nil:
			// The scan's own deadline or cancellation, not actionable here. A
			// client timeout is not this case and falls through (CF-B42).
		default:
			slog.Warn("tm fetch failed", "artist", a.Name, "err", err)
			d.Failed.add(a.ID)
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	out := make([]Concert, 0, len(tmEvents))
	for _, e := range tmEvents {
		out = append(out, tmEventToConcert(e, a))
	}
	// Escalate to the fallback chain only when Ticketmaster actually reported
	// nothing. A quota skip is not evidence the artist has no shows, and the
	// fallback is far more expensive than the call we just declined to spend.
	//
	// With Bandsintown gone this is the single secondary source, so it now
	// carries every artist TM doesn't cover rather than only those neither
	// primary knew about.
	//
	// A target that arrived with its attraction ID (a hand pick) never
	// escalates: it is by definition a Ticketmaster artist, and Ticketmaster
	// having nothing on sale for it is the ordinary state of most picks, not a
	// coverage gap (docs/public-path.md §5). Gated on the ID rather than on a
	// low Score, because MinFallbackScore is operator-configurable and zero
	// would let a zero-scored pick straight through.
	if len(out) == 0 && !capped && d.Fallback != nil && a.AttractionID == "" && a.Score >= d.MinFallbackScore {
		fs.eligible.Add(1)
		// Don't even enter the chain once the scan-wide fallback budget is
		// spent — every lookup inside would queue on a 1 req/sec turnstile
		// only to be cancelled.
		if fallbackCtx.Err() != nil {
			fs.skipped.Add(1)
			return out, nil
		}
		fs.attempted.Add(1)
		fb := d.Fallback.FindEvents(fallbackCtx, a, loc)
		if len(fb) > 0 {
			fs.produced.Add(1)
		}
		// Fallback emits concerts with only artist name/ID; attach genres from
		// the Target so downstream filters still work.
		for i := range fb {
			if len(fb[i].Artist.Genres) == 0 && len(a.Genres) > 0 {
				fb[i].Artist.Genres = a.Genres
			}
		}
		out = append(out, fb...)
	}
	return out, nil
}

// needsTMResolution decides whether to (re-)ask Ticketmaster for an
// attraction ID. A row with an ID is permanent; a row without one is a
// negative cache entry that expires, so an artist who joins TM later — or
// whose name we simply failed to match — gets another chance.
func needsTMResolution(r db.ArtistResolution, hit bool) bool {
	if !hit {
		return true
	}
	if r.TicketmasterAttractionID != "" {
		return false
	}
	return time.Since(r.ResolvedAt) > NegativeResolutionTTL
}

// cacheKey composes a concert_cache key. prefix carries its own trailing
// separator (CachePrefixTicketmaster) because the discover view reads these
// rows back by that exact prefix — see FromCachedTicketmaster.
func cacheKey(prefix, artistID string, loc Location) string {
	return prefix + artistID + ":" +
		strconv.FormatFloat(loc.Latitude, 'f', 4, 64) + "," +
		strconv.FormatFloat(loc.Longitude, 'f', 4, 64) + "," +
		strconv.Itoa(loc.RadiusMiles)
}

func loadOrFetchTM(ctx context.Context, d SearchDeps, artistID, attractionID string, loc Location) ([]ticketmaster.Event, error) {
	key := cacheKey(CachePrefixTicketmaster, artistID, loc)
	if blob, fetchedAt, ok, err := db.GetCachedConcertsAt(ctx, d.Pool, key, d.CacheTTL); err != nil {
		slog.Warn("cache read failed", "key", key, "err", err)
	} else if ok {
		var out []ticketmaster.Event
		if err := json.Unmarshal(blob, &out); err == nil {
			// A cached listing is as old as its row, not as new as this scan.
			stampAsOf(out, fetchedAt)
			return out, nil
		}
	}
	// Cache miss — this becomes a real upstream call, so it spends quota.
	if !rate.Allow(ctx, rate.SourceTicketmaster) {
		return nil, errRateCapped
	}
	// One permit per upstream request, not one per artist. SearchEvents
	// follows pagination for an attraction with more than a page of events in
	// radius, and each of those pages is its own request against the account's
	// Ticketmaster allowance — charging a single permit for all of them is the
	// mistake that makes a per-user cap mean a fraction of its stated
	// number. The permit above covers page 0; this covers every page after it.
	//
	// A refusal is not an error here: page 0 already succeeded, so there are
	// real events to return. It is recorded as a denial on the reservation,
	// which rate.Reservations.PrimaryExhausted reports at the end of Search and
	// which becomes IncompleteError.RateCapped — so the snapshot is marked
	// incomplete and retried after the UTC day rolls over, without this call
	// site having to say anything.
	morePages := func() bool { return rate.Allow(ctx, rate.SourceTicketmaster) }

	askedAt := time.Now()
	evs, complete, err := d.TM.SearchEvents(ctx, attractionID, loc.Latitude, loc.Longitude, loc.RadiusMiles, morePages)
	if err != nil {
		if len(evs) == 0 {
			return nil, fmt.Errorf("tm: %w", err)
		}
		// Partial: a later page failed after earlier ones succeeded. Keep what
		// arrived, but it must not be cached below.
		//
		// Deliberately not returned as an error, and so not counted toward
		// scan incompleteness: one artist's transient 5xx would mark the whole
		// snapshot stale and re-run a 200-artist scan, which is the rescan
		// loop the fallback-budget note warns about. Skipping the cache write
		// is the cheaper fix and it self-heals — the next scan re-fetches this
		// artist from scratch instead of being answered by a truncated entry.
		// A quota refusal is the case that genuinely cannot self-heal today,
		// and that one does mark the scan incomplete, via the denial above.
		slog.Warn("tm events partially fetched",
			"attraction", attractionID, "events", len(evs), "err", err)
		d.Failed.add(artistID)
	}
	// Only a complete result may be cached. A truncated one written here would
	// be served for the whole CacheTTL (12h), which turns a transient quota
	// refusal or a failed page into a short listing that no later scan can
	// correct — the cache would keep answering before the fetch is reached.
	if complete {
		if blob, err := json.Marshal(evs); err == nil {
			_ = db.SaveCachedConcerts(ctx, d.Pool, key, blob)
		}
	}
	stampAsOf(evs, askedAt)
	return evs, nil
}

// stampAsOf records when Ticketmaster answered on each listing. The time is
// not part of the cached blob (ticketmaster.Event.AsOf is never serialized):
// it comes from the cache row, so a listing served from the cache for twelve
// hours stays twelve hours old and cannot overwrite a newer answer someone
// else's scan stored meanwhile (CF-B43).
//
// A listing cached before status existed has no mark that its status was read,
// so it gets no time and does not vote (see ticketmaster.Event.StatusKnown).
func stampAsOf(evs []ticketmaster.Event, at time.Time) {
	for i := range evs {
		if evs[i].StatusRead() {
			evs[i].AsOf = at
		}
	}
}

// applyListing copies what a Ticketmaster listing says about the show itself
// onto a concert built from it: its status (and the right to vote on it when
// listings merge), when it was asked, and its event ID (CF-B43), and when its
// tickets go on sale (CF-B44).
func applyListing(c *Concert, e ticketmaster.Event) {
	c.Status = e.Status
	c.voted = e.StatusRead()
	c.AsOf = e.AsOf
	if c.voted {
		c.Sales = listingSales(e)
	}
	if e.ID != "" {
		c.EventIDs = []string{e.ID}
	}
}

func artistRefFromTarget(a Target) ArtistRef {
	return ArtistRef{ID: a.ID, Name: a.Name, Genres: a.Genres}
}

func tmEventToConcert(e ticketmaster.Event, a Target) Concert {
	c := Concert{
		Artist:    artistRefFromTarget(a),
		Date:      e.Start,
		LocalDate: e.LocalDate,
		Venue:     e.Venue.Name,
		City:      e.Venue.City,
		State:     e.Venue.State,
		Country:   e.Venue.Country,
		Latitude:  e.Venue.Latitude,
		Longitude: e.Venue.Longitude,
		Links:     []TicketLink{{Source: SourceTicketmaster, URL: e.URL}},

		EventName:  e.Name,
		IsFestival: e.IsFestival,
	}
	applyListing(&c, e)
	c.Lineup = lineupNames(e.Lineup)
	names := make([]string, 0, len(e.Lineup))
	for _, at := range e.Lineup {
		names = append(names, at.Name)
	}
	c.Billing = billingOf(names, a.Name)
	c.DedupKey = DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	return c
}
