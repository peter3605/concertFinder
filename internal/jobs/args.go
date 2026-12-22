package jobs

import (
	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// MaxWorkers is MaxWorkers of River's default queue. It is here so that the
// DB_MAX_CONNS warning in main.go and the send lock's pool test read the same
// number: each send holds two pooled connections (db.WithSendLock).
const MaxWorkers = 5

// RefreshAffinityArgs recomputes one user's affinity profile out-of-band.
type RefreshAffinityArgs struct {
	UserID uuid.UUID `json:"user_id"`
}

func (RefreshAffinityArgs) Kind() string { return "refresh_affinity" }

// InsertOpts bounds retries and collapses duplicate enqueues, neither of
// which river's defaults do.
//
// MaxAttempts: the default is 25. A profile that cannot be computed —
// a revoked Spotify grant is the common case — is not going to compute on the
// twenty-fifth try either, and each attempt is a full six-endpoint fan-out
// against the user's Spotify quota.
//
// UniqueOpts: the nightly fanout and the scan path can both want a refresh for
// the same user, and hydration is expensive enough that running it twice
// concurrently is pure waste. Same shape as ScanConcertsArgs — terminal states
// stay out of the list so a finished refresh doesn't block the next one.
func (RefreshAffinityArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: AffinityMaxAttempts,
		UniqueOpts: river.UniqueOpts{
			ByArgs: true, // per user
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStatePending,
				rivertype.JobStateRunning,
				rivertype.JobStateScheduled,
				rivertype.JobStateRetryable,
			},
		},
	}
}

// FanoutAffinityRefreshArgs is enqueued by the daily periodic schedule. Its
// worker finds active users and enqueues one RefreshAffinityArgs per user.
// Splitting it in two keeps the periodic tick tiny and makes retries per-user.
type FanoutAffinityRefreshArgs struct{}

func (FanoutAffinityRefreshArgs) Kind() string { return "fanout_affinity_refresh" }

// ScanConcertsArgs runs the full TM + BIT + fallback fan-out for one user at
// one location, writes the merged result to user_concert_snapshots. Enqueued
// on login (pre-warm), by the SWR read path when the snapshot is stale, and
// by the daily fanout.
//
// Location is baked into args (rather than re-read from DB inside the worker)
// so the snapshot's location_key matches the caller's expectation even if
// the user changes location mid-flight.
type ScanConcertsArgs struct {
	UserID      uuid.UUID `json:"user_id"`
	Latitude    float64   `json:"latitude"`
	Longitude   float64   `json:"longitude"`
	RadiusMiles int       `json:"radius_miles"`
}

func (ScanConcertsArgs) Kind() string { return "scan_concerts" }

// InsertOpts governs retries and, critically, concurrency for this job type.
//
// MaxAttempts: river's default is 25, which for an account that can never
// scan successfully (a revoked Spotify grant, say) means two dozen full
// 200-artist fan-outs.
//
// UniqueOpts: at most ONE scan per (user, location) may exist in any
// non-final state. A time-window uniqueness (the previous ByPeriod: 30s)
// does not do this — a scan takes ~60s, so the window lapsed while the job
// was still running and a second scan started underneath it. The two then
// starved each other: the first reserves the user's whole daily quota
// block up front, so the second got zero permits, reported rate_capped,
// and wrote complete=false over the first one's good snapshot. Observed
// live as a concert list oscillating between 20 and 21 results with a
// permanent "refreshing" spinner.
//
// Completed/cancelled/discarded are deliberately NOT in the state list:
// once a scan finishes, a genuinely stale snapshot must be refreshable.
func (ScanConcertsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: ScanMaxAttempts,
		UniqueOpts: river.UniqueOpts{
			ByArgs: true, // per user + location
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStatePending,
				rivertype.JobStateRunning,
				rivertype.JobStateScheduled,
				rivertype.JobStateRetryable,
			},
		},
	}
}

// FanoutScanConcertsArgs is the periodic-tick counterpart. Its worker finds
// active users with saved locations and enqueues one ScanConcertsArgs per user.
type FanoutScanConcertsArgs struct{}

func (FanoutScanConcertsArgs) Kind() string { return "fanout_scan_concerts" }

// SendDigestArgs sends the weekly digest email to one opted-in user.
type SendDigestArgs struct {
	UserID uuid.UUID `json:"user_id"`
}

func (SendDigestArgs) Kind() string { return "send_digest" }

// InsertOpts bounds retries, for the reason EmailMaxAttempts records: the
// ledger is now written after a successful send, so a retry is a real SMTP
// attempt rather than the silent no-op it used to be.
func (SendDigestArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: EmailMaxAttempts}
}

// FanoutSendDigestArgs is the periodic-tick counterpart: finds opted-in
// users with a stored email and enqueues one SendDigestArgs each.
type FanoutSendDigestArgs struct{}

func (FanoutSendDigestArgs) Kind() string { return "fanout_send_digest" }

// JanitorArgs prunes stale rows: rate_ledger > 90 days, concert_cache > 7
// days, oauth_handshakes past expiry, snapshots whose location hasn't been
// used in 30 days. Runs daily.
type JanitorArgs struct{}

func (JanitorArgs) Kind() string { return "janitor" }

// SendInstantNotifyArgs delivers an immediate email for a specific set of
// newly-discovered concerts (dedup_keys) belonging to artists the user has
// subscribed to. Enqueued by the ScanConcerts worker after each successful
// scan; the concert bodies are looked up out of the just-written snapshot.
type SendInstantNotifyArgs struct {
	UserID    uuid.UUID `json:"user_id"`
	DedupKeys []string  `json:"dedup_keys"`
}

func (SendInstantNotifyArgs) Kind() string { return "send_instant_notify" }

// InsertOpts bounds retries; see SendDigestArgs.InsertOpts.
func (SendInstantNotifyArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: EmailMaxAttempts}
}

// SendPushArgs delivers APNs notifications for a specific set of
// newly-discovered concerts belonging to subscribed artists. Enqueued by the
// ScanConcerts worker from the same point as SendInstantNotifyArgs.
//
// Separate from SendInstantNotifyArgs rather than a channel field on it: the
// two have independent opt-ins, independent ledger channels, and independent
// failure modes (SMTP vs APNs). One job that did both would retry the
// delivered half whenever the other failed.
type SendPushArgs struct {
	UserID    uuid.UUID `json:"user_id"`
	DedupKeys []string  `json:"dedup_keys"`
}

func (SendPushArgs) Kind() string { return "send_push" }

// InsertOpts bounds retries. River's default of 25 would keep re-pushing at a
// device that is gone; the worker retires permanently-dead tokens on its own,
// so the remaining retryable failures are transient and a handful is enough.
func (SendPushArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: PushMaxAttempts}
}

// SeedDiscoverArgs fetches city-wide Ticketmaster listings into concert_cache
// so the signed-out discover view has something to show. Runs daily; see
// SeedDiscoverWorker for why it exists and what it charges.
type SeedDiscoverArgs struct{}

func (SeedDiscoverArgs) Kind() string { return "seed_discover" }

// InsertOpts bounds retries and collapses duplicate enqueues.
//
// MaxAttempts: river's default of 25 would re-fetch every city two dozen
// times against a shared allowance for a backdrop nobody is waiting on.
//
// UniqueOpts: the job takes no arguments, so ByState alone is the whole
// identity — at most one seed run outstanding at a time. Without it a
// scheduler tick landing on a slow run would start a second one that
// re-fetches and re-charges for the same cities.
func (SeedDiscoverArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: SeedDiscoverMaxAttempts,
		UniqueOpts: river.UniqueOpts{
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStatePending,
				rivertype.JobStateRunning,
				rivertype.JobStateScheduled,
				rivertype.JobStateRetryable,
			},
		},
	}
}

// SweepShowNoticesArgs is the hourly tick that finds who is owed a notice about
// a saved show that was canceled or postponed (CF-B43). It carries nothing: the
// database says who is owed what, so a restart or a missed hour is made up by
// the next one.
type SweepShowNoticesArgs struct{}

func (SweepShowNoticesArgs) Kind() string { return "sweep_show_notices" }

// SendShowNoticeArgs sends one person's owed notices on one channel as one
// message. It names no shows: the job asks the database again, so what it sends
// is what is owed when it runs.
type SendShowNoticeArgs struct {
	UserID  uuid.UUID `json:"user_id"`
	Channel string    `json:"channel"` // "email" | "push"
}

func (SendShowNoticeArgs) Kind() string { return "send_show_notice" }

// InsertOpts: bounded retries as every send has (EmailMaxAttempts is the same
// number as PushMaxAttempts), and one job per (person, channel) in any
// non-terminal state, so two sweeps in a row queue one send. Terminal states stay
// out, so a finished job does not block the notice owed next week.
func (SendShowNoticeArgs) InsertOpts() river.InsertOpts {
	return noticeInsertOpts()
}

// SendOnSaleReminderArgs sends one person's owed on-sale reminders on one
// channel as one message (CF-B44b). It names no shows, like SendShowNoticeArgs.
type SendOnSaleReminderArgs struct {
	UserID  uuid.UUID `json:"user_id"`
	Channel string    `json:"channel"` // "email" | "push"
}

func (SendOnSaleReminderArgs) Kind() string { return "send_on_sale_reminder" }

// InsertOpts: see SendShowNoticeArgs.InsertOpts.
func (SendOnSaleReminderArgs) InsertOpts() river.InsertOpts {
	return noticeInsertOpts()
}

func noticeInsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: EmailMaxAttempts,
		UniqueOpts: river.UniqueOpts{
			ByArgs: true,
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStatePending,
				rivertype.JobStateRunning,
				rivertype.JobStateScheduled,
				rivertype.JobStateRetryable,
			},
		},
	}
}
