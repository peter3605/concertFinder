package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/peterho/concertfinder/internal/push"
)

// Config holds runtime configuration sourced from process environment.
// Variables are defined in docs/design.md Appendix A plus a Phase 1 hardcoded
// location (§10.1: location picker is Phase 2).
type Config struct {
	SpotifyClientID    string
	SpotifyRedirectURI string
	TicketmasterAPIKey string
	DatabaseURL        string
	// DBMaxConns sizes the pgx pool. pgx's own default is max(4, NumCPU) --
	// four on a t4g.small -- and that pool is shared by river's notifier (one
	// connection held open forever), its elector, producer and completer, five
	// job workers and every HTTP request. Running out is not an error: callers
	// block inside Acquire until their context expires, so it shows up as slow
	// requests and scans that spend their budget queueing. 0 = package default
	// (db.DefaultMaxConns).
	DBMaxConns          int
	EncryptionKey       string
	SessionCookieDomain string
	ListenAddr          string
	UserLatitude        float64
	UserLongitude       float64
	UserRadiusMiles     int

	// Phase 2 fallback chain (design §5.4). Off by default.
	Phase2Enabled     bool
	Phase2MinScore    float64
	BraveSearchAPIKey string
	// Phase2FallbackBudgetSeconds caps total fallback wall-clock per scan.
	// The chain's lookups are globally serialized at 1 req/sec, so without
	// a cap they can consume an entire ScanBudget on a cold profile and
	// starve the TM/BIT fan-out that produces most results. 0 = package
	// default (60s); negative disables the fallback outright.
	Phase2FallbackBudgetSeconds int
	// Phase2FallbackConcurrency is how many scans may use the fallback
	// chain at once, process-wide. The budget above is per-scan wall-clock
	// but the resolvers behind it share one 1 req/sec turnstile each, so
	// letting every scan in divides that throughput without reducing anyone's
	// budget — coverage silently thins as users are added. 1 matches the
	// turnstiles; <= 0 removes the limit.
	Phase2FallbackConcurrency int

	// SWR staleness threshold for user_concert_snapshots. When a request
	// finds a snapshot older than this, it enqueues a background refresh
	// (and still returns the stale snapshot immediately).
	SnapshotStaleAfterHours int

	// UTC hours at which the four daily jobs run. Wall-clock times rather
	// than intervals: river's periodic scheduler re-anchors to process start,
	// so an interval schedule drifts on every deploy and never fires at all
	// on a process that restarts more often than the interval.
	//
	// DailyDigestHourUTC must trail DailyScanHourUTC by at least
	// MinScanDigestGapHours — the digest reads the snapshot the scan writes,
	// so running them together means every email describes the *previous*
	// day's scan.
	DailyAffinityHourUTC int
	DailyScanHourUTC     int
	DailyDigestHourUTC   int
	DailyJanitorHourUTC  int
	DailySeedHourUTC     int

	// DigestWeekday is the day the digest goes out (DIGEST_WEEKDAY, default
	// Thursday, so it lands before the usual Friday general on-sales). The
	// digest is weekly since CF-B26 and runs at DailyDigestHourUTC on this
	// day; the env name keeps "DAILY" because renaming it is an SSM change,
	// and render-env.sh rewrites .env from SSM on every deploy.
	DigestWeekday    time.Weekday
	digestWeekdayErr error

	// OnSaleReminderHours is how long before a show's public on-sale the one
	// reminder goes out (ON_SALE_REMINDER_HOURS, 1 to 168; CF-B44). Unset or 0
	// means no reminders are sent: a merge with nothing set starts no mail or
	// push.
	OnSaleReminderHours int
	onSaleReminderErr   error

	// DiscoverSeedCities are the places the daily seed fetches listings for,
	// so the signed-out landing page has something to show in them.
	//
	// It needs a list at all because /api/discover is served entirely from
	// concert_cache, and every other row in that table was written by a
	// signed-in user's scan of their own city. Until enough real accounts
	// scan enough real places, the first screen a stranger sees renders
	// nothing -- silently, since an empty section is also what a healthy
	// quiet week looks like.
	//
	// Empty disables the seed entirely.
	DiscoverSeedCities []SeedCity
	// discoverSeedCitiesErr carries a DISCOVER_SEED_CITIES parse failure from
	// Load to Validate. Kept rather than logged: a typo that silently drops a
	// city is exactly the failure this feature exists to prevent, and it
	// would present as the landing page being empty in one market.
	discoverSeedCitiesErr error

	// Per-user daily caps on outbound API calls (design §8.3). 0 disables
	// enforcement for that source.
	//
	// Size these against a COLD scan, which is
	// spotify.MaxScoredArtists (200) x ticketmaster.CallsPerArtistColdScan
	// (2) = 400, not against the artist count alone. Ticketmaster resolution
	// is two-stage, so a warm cache costs ~1 call per artist and a first-ever
	// scan costs ~2.
	//
	// This has now been undersized twice, in the same direction, for two
	// different reasons. 100 was below even the warm number, so no user could
	// ever cover their profile. 250 cleared the warm number and looked
	// generous — and the first real scan died at exactly 250/250 having
	// covered ~125 artists, writing a snapshot with 65 shows and
	// complete=false. Neither failure raises an error; both present as a
	// concert list quietly holding a fraction of the shows it should.
	//
	// A cold scan is not the whole of a new user's first day. The default is
	// 700: 400 for the cold scan, plus ~200 for one location change the same
	// day (a second scan at a new location_key, warm by then, so ~1 call per
	// artist), plus headroom. At 500 the second scan got ~100 permits, came
	// back complete=false and set retry_after to the next UTC midnight, so
	// the first thing a new user did after signing up — say where they live —
	// left them with a truncated feed and refresh locked for the day.
	//
	// The trade-off is real and is the reason this is not simply set higher:
	// TM's account-wide budget is 5000/day, so 700 per user fits ~7 users
	// spending their full cap where 500 fitted ~10. What makes that the
	// right side of the trade is RateCapTMAccountDaily below — exceeding the
	// shared ceiling is a dated retry_after rather than upstream 403s that
	// arrive looking exactly like artists with no shows. Most days a user
	// spends far less than the cap, since a warm scan is ~200.
	RateCapTMPerUserDaily int
	// Account-wide daily ceilings. These are the numbers the upstream
	// actually enforces -- Ticketmaster's 5000/day is per API key, not per
	// user of ours -- so per-user caps alone let N users multiply past it.
	RateCapTMAccountDaily int

	// InviteRequired gates SIGNUPS -- not logins -- on an invite code.
	// Existing accounts are unaffected, so turning it on never locks out
	// somebody who is already here.
	//
	// It defaults to TRUE, which is the unusual choice and the deliberate
	// one. The account-wide Ticketmaster ceiling is what decides whether
	// signed-in users get a complete feed, and jobs.scanQuotaFor reserves
	// 400 permits for a full 200-artist scan, so RateCapTMAccountDaily
	// (5000) is about twelve cold scans a day. The nightly fanout runs one
	// per active user. Both directions of a wrong default are silent, so
	// the tie is broken by which is recoverable: refusing a signup is a
	// message to one person who can be sent a code, while an uncapped
	// signup window quietly spends the shared allowance and presents to
	// everyone else as a half-empty feed. main.go logs which mode it is in
	// at startup, because a gate nobody can see is the other way this goes
	// wrong.
	//
	// Spotify's own User Management list is a second, stricter gate in front
	// of this one for Spotify sign-ins. The app is on Spotify's Personal tier
	// (the platform terms of 2026-12-08, applied to existing apps from
	// 2027-01-07), which admits the owner plus up to five other accounts.
	// Business tier lifts that but needs a registered business, business
	// verification (KYB) and Spotify's approval of the integration, and is
	// not being pursued (docs/public-path.md). This gate is what bounds every
	// other way in.
	InviteRequired bool

	// EmailLoginDailyCap is the most sign-in and verification mails the
	// deployment sends in any 24 hours (EMAIL_LOGIN_DAILY_CAP, default 200).
	// It protects SES sending reputation, which every user's digest shares:
	// the per-IP and per-address limits bound one caller, this bounds all of
	// them. Past it, /api/auth/email/start still answers 202 and sends
	// nothing, and the refusal is logged. Zero or less disables the ceiling.
	EmailLoginDailyCap int

	// ReviewLoginEmail and ReviewLoginCode are App Review's way in (CF-38,
	// docs/public-path.md §6.2): a reviewer cannot read a mailbox, so a login
	// started for exactly this address is issued this code instead of a
	// random one, and nothing is mailed. Everything after that is the
	// ordinary code path -- single use, 15 minutes, five guesses, the
	// per-address and daily limits. Both come from SSM
	// (REVIEW_LOGIN_EMAIL, REVIEW_LOGIN_CODE) and the bypass exists only
	// when both are set. The code is a credential: it lives in SSM and in
	// the App Store Connect review notes, never in the repo.
	ReviewLoginEmail string
	ReviewLoginCode  string

	// SpotifyMaxUsers caps how many accounts may hold a Spotify identity
	// (SPOTIFY_MAX_USERS, default 5). The Personal tier admits the app's
	// owner plus up to five others, six in all; the default of 5 counts the
	// owner's own account among them, which leaves one place on the Spotify
	// dashboard that this cap never hands out.
	// Only a new Spotify signup is refused; returning users never are, and
	// the refusal happens before any invite code is spent. Zero is a real
	// cap meaning "no new Spotify accounts". It does not replace the
	// Spotify dashboard, which remains the real gate; it makes the refusal
	// ours, with a message, instead of Spotify's.
	SpotifyMaxUsers int

	// SpotifyMaxConcurrency bounds in-flight Spotify Web API requests across
	// the whole process (SPOTIFY_MAX_CONCURRENCY, default 4). Spotify's
	// Personal-tier limits are account-level and include short-burst rate
	// limits, and without a bound the nightly affinity fanout bursts about 60
	// requests at once (five river workers times ~13 per hydration). Zero or
	// an unparseable value means the default, never "unlimited".
	SpotifyMaxConcurrency int

	// ConcertCacheTTLHours is how long cached per-artist upstream responses
	// stay trusted. 0 = package default (12h). Longer means fewer quota-
	// spending scans; shorter means fresher listings.
	ConcertCacheTTLHours int

	// Email digest (design §10.3, Phase 3). SMTP config; when empty the
	// sender runs in "log" mode and writes messages to slog instead.
	EmailDeliveryMode string // "smtp" or "log" (default: log)
	SMTPHost          string
	SMTPPort          int
	SMTPUsername      string
	SMTPPassword      string
	SMTPFrom          string
	// SiteBaseURL is the public base (e.g. https://your-domain.com) prepended
	// to unsubscribe links in outgoing digests. Local dev can leave blank
	// (falls back to https://127.0.0.1:3000).
	SiteBaseURL string

	// SiteDomain is the bare apex this deployment serves. Nothing in this
	// binary uses it — it belongs to Caddy, whose site block is literally
	// `{$SITE_DOMAIN} {`. It is read here anyway because it arrives in the
	// same .env, and both of its failure modes are silent from inside the
	// app: empty, the site block degenerates into a global options block and
	// Caddy crash-loops behind a healthy-looking api container; disagreeing
	// with SiteBaseURL, the certificate is issued for a name that none of the
	// emailed links point at. Validate checks both.
	SiteDomain string

	// ContactEmail is rendered on Privacy/Terms pages, used as the SES
	// operator contact, and interpolated into the User-Agent sent to
	// MusicBrainz and Nominatim. It has no default, deliberately: the one it
	// used to have was a maintainer's personal address, so an unset variable
	// in production published a private mailbox as the operator contact of a
	// public, deployed service. There is no address that is correct for
	// someone else's deployment, so Validate requires this rather than
	// substituting anything.
	ContactEmail string

	// --- iOS client (docs/ios-app-plan.md Appendix A) ---

	// APNs credentials. Token-based auth: one key per team, no annual
	// certificate rotation. APNSP8Key is the PEM contents, not a path — it
	// arrives as an SSM SecureString like every other secret here. Never log
	// it.
	APNSKeyID       string
	APNSTeamID      string
	APNSBundleID    string
	APNSP8Key       string
	APNSEnvironment string // "sandbox" | "production"

	// Sign in with Apple (CF-35, docs/public-path.md section 4.1). Optional
	// as a set: all empty disables the Apple routes (they 404), and Validate
	// refuses a partial set for the APNs reason -- half a configuration wires
	// up and then fails every sign-in. The names are the SSM parameters CF-34
	// created; the key is a separate .p8 from APNS_P8_KEY so rotating one
	// cannot break the other, and it arrives newline-escaped the same way.
	// The iOS audience is the bundle ID, read from APNSBundleID.
	AppleTeamID     string
	AppleServicesID string // the web client_id and the web token's aud
	AppleKeyID      string
	AppleP8Key      string

	// IOSAppID is "<TeamID>.<BundleID>", served in the
	// apple-app-site-association file.
	IOSAppID string

	// MobileCallbackURL is the universal link /api/auth/callback redirects to
	// after an app-initiated login, e.g. https://<domain>/app/auth/callback.
	// Empty disables the mobile auth flow outright rather than letting it
	// complete into a session the app cannot read.
	MobileCallbackURL string

	// MinIOSBuild is the oldest client build this server supports, returned
	// by /api/site-info. 0 means no floor.
	MinIOSBuild int

	// SigningKey is used for HMAC over CSRF and unsubscribe tokens.
	// Separated from EncryptionKey so a signing-key rotation doesn't
	// invalidate stored refresh-token ciphertexts. 32 bytes hex; falls back
	// to EncryptionKey with a KDF suffix when unset so single-key deploys
	// still work.
	SigningKey string
}

// Load reads configuration from the environment.
// TODO: tighten validation once each integration lands.
func Load() (*Config, error) {
	c := &Config{
		SpotifyClientID:     os.Getenv("SPOTIFY_CLIENT_ID"),
		SpotifyRedirectURI:  os.Getenv("SPOTIFY_REDIRECT_URI"),
		TicketmasterAPIKey:  os.Getenv("TICKETMASTER_API_KEY"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		EncryptionKey:       os.Getenv("ENCRYPTION_KEY"),
		SessionCookieDomain: os.Getenv("SESSION_COOKIE_DOMAIN"),
		ListenAddr:          os.Getenv("LISTEN_ADDR"),
	}
	if c.ListenAddr == "" {
		c.ListenAddr = ":8080"
	}
	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	c.UserLatitude, _ = strconv.ParseFloat(os.Getenv("USER_LATITUDE"), 64)
	c.UserLongitude, _ = strconv.ParseFloat(os.Getenv("USER_LONGITUDE"), 64)
	if r, err := strconv.Atoi(os.Getenv("USER_RADIUS_MILES")); err == nil && r > 0 {
		c.UserRadiusMiles = r
	} else {
		c.UserRadiusMiles = 50
	}

	c.Phase2Enabled = os.Getenv("PHASE2_FALLBACKS_ENABLED") == "1" || strings.EqualFold(os.Getenv("PHASE2_FALLBACKS_ENABLED"), "true")
	if f, err := strconv.ParseFloat(os.Getenv("PHASE2_MIN_SCORE"), 64); err == nil {
		c.Phase2MinScore = f
	} else {
		c.Phase2MinScore = 2.0
	}
	c.BraveSearchAPIKey = os.Getenv("BRAVE_SEARCH_API_KEY")
	// Not intEnv: that clamps negatives to the default, and negative is a
	// meaningful value here ("skip the fallback entirely").
	if v, err := strconv.Atoi(os.Getenv("PHASE2_FALLBACK_BUDGET_SECONDS")); err == nil {
		c.Phase2FallbackBudgetSeconds = v
	}
	// Same reasoning: 0 and negative both mean "no admission limit", which
	// intEnv would swallow.
	c.Phase2FallbackConcurrency = 1
	if v, err := strconv.Atoi(os.Getenv("PHASE2_FALLBACK_CONCURRENCY")); err == nil {
		c.Phase2FallbackConcurrency = v
	}
	if h, err := strconv.Atoi(os.Getenv("SNAPSHOT_STALE_AFTER_HOURS")); err == nil && h > 0 {
		c.SnapshotStaleAfterHours = h
	} else {
		c.SnapshotStaleAfterHours = 6
	}
	// Daily job times. Defaults put the fanout scan at 07:00 UTC (early
	// morning across the US) and the digest two hours later, which clears the
	// scan's 60-minute spread plus its budget and retries.
	c.DailyAffinityHourUTC = hourEnv("DAILY_AFFINITY_HOUR_UTC", 6)
	c.DailyScanHourUTC = hourEnv("DAILY_SCAN_HOUR_UTC", 7)
	c.DailyDigestHourUTC = hourEnv("DAILY_DIGEST_HOUR_UTC", 9)
	c.DigestWeekday, c.digestWeekdayErr = parseWeekday(os.Getenv("DIGEST_WEEKDAY"), time.Thursday)
	c.DailyJanitorHourUTC = hourEnv("DAILY_JANITOR_HOUR_UTC", 10)
	c.OnSaleReminderHours, c.onSaleReminderErr = parseReminderHours(os.Getenv("ON_SALE_REMINDER_HOURS"))
	// Ahead of the affinity refresh and the nightly scan: the seed spends
	// account quota those two also draw on, and it is the cheapest of the
	// three, so it goes first rather than competing with the tail of a
	// fanout.
	c.DailySeedHourUTC = hourEnv("DAILY_SEED_HOUR_UTC", 5)
	c.DiscoverSeedCities, c.discoverSeedCitiesErr = parseSeedCities(os.Getenv("DISCOVER_SEED_CITIES"))
	// Defaults sized so one full scan of a 200-artist profile fits inside a
	// day's allowance for each source; see the field comments.
	// 700 = a cold scan, MaxScoredArtists (200) x CallsPerArtistColdScan (2)
	// = 400, plus ~200 for one same-day location change, plus headroom.
	// Matches what .env.example ships; see the field comment.
	c.RateCapTMPerUserDaily = intEnv("RATE_CAP_TM_PER_USER_DAILY", 700)
	// Defaults are the documented upstream allowances, so an operator who
	// sets nothing is bounded by the real limit rather than by nothing.
	c.RateCapTMAccountDaily = intEnv("RATE_CAP_TM_ACCOUNT_DAILY", 5000)
	c.InviteRequired = boolEnv("INVITE_REQUIRED", true)
	c.EmailLoginDailyCap = intEnv("EMAIL_LOGIN_DAILY_CAP", 200)
	c.ReviewLoginEmail = strings.ToLower(strings.TrimSpace(os.Getenv("REVIEW_LOGIN_EMAIL")))
	c.ReviewLoginCode = strings.TrimSpace(os.Getenv("REVIEW_LOGIN_CODE"))
	c.SpotifyMaxUsers = intEnv("SPOTIFY_MAX_USERS", 5)
	c.SpotifyMaxConcurrency = intEnv("SPOTIFY_MAX_CONCURRENCY", 4)
	if c.SpotifyMaxConcurrency < 1 {
		c.SpotifyMaxConcurrency = 4
	}
	c.ConcertCacheTTLHours = intEnv("CONCERT_CACHE_TTL_HOURS", 0)
	c.DBMaxConns = intEnv("DB_MAX_CONNS", 0)

	c.EmailDeliveryMode = strings.ToLower(strings.TrimSpace(os.Getenv("EMAIL_DELIVERY_MODE")))
	if c.EmailDeliveryMode == "" {
		c.EmailDeliveryMode = "log"
	}
	c.SMTPHost = os.Getenv("SMTP_HOST")
	c.SMTPPort = intEnv("SMTP_PORT", 587)
	c.SMTPUsername = os.Getenv("SMTP_USERNAME")
	c.SMTPPassword = os.Getenv("SMTP_PASSWORD")
	c.SMTPFrom = os.Getenv("SMTP_FROM")
	c.SiteBaseURL = strings.TrimRight(os.Getenv("SITE_BASE_URL"), "/")
	if c.SiteBaseURL == "" {
		c.SiteBaseURL = "https://127.0.0.1:3000"
	}
	c.SiteDomain = strings.TrimSpace(os.Getenv("SITE_DOMAIN"))
	c.ContactEmail = strings.TrimSpace(os.Getenv("CONTACT_EMAIL"))
	c.APNSKeyID = strings.TrimSpace(os.Getenv("APNS_KEY_ID"))
	c.APNSTeamID = strings.TrimSpace(os.Getenv("APNS_TEAM_ID"))
	c.APNSBundleID = strings.TrimSpace(os.Getenv("APNS_BUNDLE_ID"))
	c.APNSP8Key = os.Getenv("APNS_P8_KEY")
	c.APNSEnvironment = strings.ToLower(strings.TrimSpace(os.Getenv("APNS_ENVIRONMENT")))
	if c.APNSEnvironment == "" {
		// Production is the safe default: a sandbox client pointed at the
		// production host fails loudly with BadDeviceToken, whereas a
		// production build silently pushing to the sandbox host reaches
		// nobody and reports success.
		c.APNSEnvironment = "production"
	}
	c.AppleTeamID = strings.TrimSpace(os.Getenv("APPLE_TEAM_ID"))
	c.AppleServicesID = strings.TrimSpace(os.Getenv("APPLE_SERVICES_ID"))
	c.AppleKeyID = strings.TrimSpace(os.Getenv("APPLE_SIGNIN_KEY_ID"))
	c.AppleP8Key = os.Getenv("APPLE_SIGNIN_P8_KEY")
	c.IOSAppID = strings.TrimSpace(os.Getenv("IOS_APP_ID"))
	if c.IOSAppID == "" && c.APNSTeamID != "" && c.APNSBundleID != "" {
		// The two halves are already configured for APNs; deriving it saves
		// a variable whose only failure mode is disagreeing with them.
		c.IOSAppID = c.APNSTeamID + "." + c.APNSBundleID
	}
	c.MobileCallbackURL = strings.TrimRight(strings.TrimSpace(os.Getenv("MOBILE_CALLBACK_URL")), "/")
	c.MinIOSBuild = intEnv("MIN_IOS_BUILD", 0)

	c.SigningKey = os.Getenv("SIGNING_KEY")
	for k, v := range map[string]string{
		"SPOTIFY_CLIENT_ID":     c.SpotifyClientID,
		"SPOTIFY_REDIRECT_URI":  c.SpotifyRedirectURI,
		"TICKETMASTER_API_KEY":  c.TicketmasterAPIKey,
		"ENCRYPTION_KEY":        c.EncryptionKey,
		"SESSION_COOKIE_DOMAIN": c.SessionCookieDomain,
	} {
		if v == "" {
			slog.Warn("config missing (ok during scaffolding)", "var", k)
		}
	}
	return c, nil
}

// SpotifyCallbackPath is where the OAuth callback handler is actually
// mounted (chi: /api → /auth → auth.Mount). The redirect URI registered in
// Spotify's dashboard has to end in exactly this.
const SpotifyCallbackPath = "/api/auth/callback"

// Validate reports configuration problems serious enough that the process
// should not come up. Load stays permissive — it is also used by tests and by
// half-configured local checkouts — so this is the gate main() runs before
// binding a port.
//
// It exists because the failure modes here are all silent. A missing or
// malformed ENCRYPTION_KEY used to log one warning and then skip wiring
// *every* auth and /me route: the site served, the SPA loaded, health checks
// went green, and login 404'd with nothing anywhere saying why. A redirect URI
// pointing at /callback instead of /api/auth/callback lands on the SPA's
// catch-all, so the browser finishes the OAuth dance on a logged-out page. A
// SITE_BASE_URL left at its loopback default puts "https://127.0.0.1:3000" in
// the unsubscribe link of real outbound email and in the User-Agent we send
// MusicBrainz and Nominatim. None of these announce themselves; all of them
// are trivially checkable here.
// SeedCity is one place the discover seed fetches listings for. Name is for
// logs and .env readability only; nothing keys off it.
type SeedCity struct {
	Name      string
	Latitude  float64
	Longitude float64
}

// defaultSeedCities are dense US concert markets, New York first because that
// is the coordinate the signed-out web page is hardcoded to and therefore the
// one city where an empty cache is guaranteed to be visible.
//
// Eight of them, at up to ticketmaster.MaxNearPages requests each, is at
// most 40 of the account's 5000 daily Ticketmaster calls -- deliberately a
// rounding error against what signed-in users spend, because this is a
// backdrop and they are the product.
var defaultSeedCities = []SeedCity{
	{"New York", 40.7128, -74.0060},
	{"Los Angeles", 34.0522, -118.2437},
	{"Chicago", 41.8781, -87.6298},
	{"San Francisco", 37.7749, -122.4194},
	{"Austin", 30.2672, -97.7431},
	{"Seattle", 47.6062, -122.3321},
	{"Atlanta", 33.7490, -84.3880},
	{"Boston", 42.3601, -71.0589},
}

// parseSeedCities reads the DISCOVER_SEED_CITIES form:
//
//	Name:lat,lng;Name:lat,lng
//
// An empty string yields the defaults. The literal "none" yields no cities,
// which is how an operator turns the seed off -- distinct from unset, because
// unset must keep working for a deployment that never sets it.
//
// A malformed entry is an error rather than a skip. Dropping one city quietly
// leaves that market's landing page empty, which is indistinguishable from
// the cache simply being cold.
func parseSeedCities(raw string) ([]SeedCity, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultSeedCities, nil
	}
	if strings.EqualFold(raw, "none") {
		return nil, nil
	}
	var out []SeedCity
	for _, entry := range strings.Split(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		name, coords, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, fmt.Errorf("DISCOVER_SEED_CITIES entry %q must be Name:lat,lng", entry)
		}
		latS, lngS, ok := strings.Cut(coords, ",")
		if !ok {
			return nil, fmt.Errorf("DISCOVER_SEED_CITIES entry %q must be Name:lat,lng", entry)
		}
		lat, err := strconv.ParseFloat(strings.TrimSpace(latS), 64)
		if err != nil {
			return nil, fmt.Errorf("DISCOVER_SEED_CITIES entry %q: bad latitude: %w", entry, err)
		}
		lng, err := strconv.ParseFloat(strings.TrimSpace(lngS), 64)
		if err != nil {
			return nil, fmt.Errorf("DISCOVER_SEED_CITIES entry %q: bad longitude: %w", entry, err)
		}
		if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
			return nil, fmt.Errorf("DISCOVER_SEED_CITIES entry %q names a point that is not on Earth", entry)
		}
		out = append(out, SeedCity{Name: strings.TrimSpace(name), Latitude: lat, Longitude: lng})
	}
	return out, nil
}

func (c Config) Validate() []error {
	var errs []error
	required := []struct{ name, val string }{
		{"SPOTIFY_CLIENT_ID", c.SpotifyClientID},
		{"SPOTIFY_REDIRECT_URI", c.SpotifyRedirectURI},
		{"TICKETMASTER_API_KEY", c.TicketmasterAPIKey},
		{"SESSION_COOKIE_DOMAIN", c.SessionCookieDomain},
	}
	for _, r := range required {
		if strings.TrimSpace(r.val) == "" {
			errs = append(errs, fmt.Errorf("%s is required", r.name))
		}
	}

	// ENCRYPTION_KEY gates refresh-token encryption, so without a valid one
	// there is no authentication at all — never a warning.
	switch key, err := hex.DecodeString(c.EncryptionKey); {
	case c.EncryptionKey == "":
		errs = append(errs, errors.New("ENCRYPTION_KEY is required (32-byte hex; generate with: openssl rand -hex 32)"))
	case err != nil:
		errs = append(errs, fmt.Errorf("ENCRYPTION_KEY must be hex-encoded: %w", err))
	case len(key) != 32:
		errs = append(errs, fmt.Errorf("ENCRYPTION_KEY must decode to 32 bytes, got %d", len(key)))
	}

	// USER_LATITUDE/USER_LONGITUDE are the fallback location every user is
	// served until they pick one, so they are also half of a snapshot identity
	// and of the scan job built from it. A garbage value does not fail: it
	// formats into a perfectly valid location_key and buys a five-minute scan
	// of nowhere, on every login, for every user who has not set a location.
	// Note Load parses these with the error discarded, so an unparseable
	// value arrives here as 0,0 — off the coast of Ghana, but in range, and
	// not something this can distinguish from someone who meant it.
	if math.IsNaN(c.UserLatitude) || math.IsInf(c.UserLatitude, 0) ||
		c.UserLatitude < -90 || c.UserLatitude > 90 {
		errs = append(errs, fmt.Errorf("USER_LATITUDE must be between -90 and 90, got %v", c.UserLatitude))
	}
	if math.IsNaN(c.UserLongitude) || math.IsInf(c.UserLongitude, 0) ||
		c.UserLongitude < -180 || c.UserLongitude > 180 {
		errs = append(errs, fmt.Errorf("USER_LONGITUDE must be between -180 and 180, got %v", c.UserLongitude))
	}

	if c.discoverSeedCitiesErr != nil {
		errs = append(errs, c.discoverSeedCitiesErr)
	}
	if c.digestWeekdayErr != nil {
		errs = append(errs, c.digestWeekdayErr)
	}
	if c.onSaleReminderErr != nil {
		errs = append(errs, c.onSaleReminderErr)
	}

	if u := c.SpotifyRedirectURI; u != "" && !strings.HasSuffix(strings.TrimRight(u, "/"), SpotifyCallbackPath) {
		errs = append(errs, fmt.Errorf(
			"SPOTIFY_REDIRECT_URI must end in %s (got %q) — any other path lands on the SPA catch-all and login completes into a logged-out page",
			SpotifyCallbackPath, u))
	}

	// A real cookie domain means real users; a loopback base URL then means
	// every unsubscribe link we mail points at the recipient's own machine.
	if !isLoopbackHost(c.SessionCookieDomain) && isLoopbackHost(c.SiteBaseURL) {
		errs = append(errs, fmt.Errorf(
			"SITE_BASE_URL is still the local default (%s) but SESSION_COOKIE_DOMAIN is %q — unsubscribe links and the MusicBrainz/Nominatim User-Agent would both point at localhost",
			c.SiteBaseURL, c.SessionCookieDomain))
	}

	// SITE_DOMAIN is not this binary's variable. It was the old box's Caddy
	// site name, where an empty one collapsed `{$SITE_DOMAIN} {` into a global
	// options block and crash-looped Caddy; the shared box's Caddy names the
	// domain in apps-infra instead, and the old Caddyfile was deleted in
	// CF-B29. It is still required and checked against SITE_BASE_URL because
	// that keeps the two from drifting apart in SSM, and the api container is
	// the only thing that ever sees the real .env: the CI preflight
	// (scripts/check-deploy-config.sh) writes a *synthetic* one.
	//
	// Gated on a real cookie domain: local dev leaves it blank.
	if !isLoopbackHost(c.SessionCookieDomain) {
		switch base := hostOf(c.SiteBaseURL); {
		case c.SiteDomain == "":
			errs = append(errs, errors.New(
				"SITE_DOMAIN is required in production — set it to the host in SITE_BASE_URL"))
		case base != "" && !strings.EqualFold(base, c.SiteDomain):
			errs = append(errs, fmt.Errorf(
				"SITE_DOMAIN (%q) and the host in SITE_BASE_URL (%q) disagree — Caddy would serve a certificate for one name while every emailed link and the MusicBrainz/Nominatim User-Agent point at the other",
				c.SiteDomain, base))
		}
	}

	// A real cookie domain with a development database is the one
	// misconfiguration no health check can see. From 2026-09-14 to 09-23
	// production ran against the compose `db` container — an empty Postgres
	// docker-compose.yml's `environment:` block had quietly substituted for
	// Neon — and admitted nobody, while /api/healthz, verify-deploy.sh and
	// the watchdog all reported green: each asks whether *a* database answers,
	// never which one. The compose override is fixed in the compose file
	// (docker-compose.box.yml today); this catches every other route to the same
	// place (a hand-edited .env, a future compose file, a stray -e flag) by
	// refusing to boot, which `up -d --wait` and verify-deploy.sh do notice.
	//
	// Gated on a real cookie domain, like SITE_DOMAIN above: the dev DSN is
	// exactly this shape and must keep working locally.
	if !isLoopbackHost(c.SessionCookieDomain) && c.DatabaseURL != "" {
		if why := devDatabaseReason(c.DatabaseURL); why != "" {
			errs = append(errs, fmt.Errorf(
				"DATABASE_URL %s, but SESSION_COOKIE_DOMAIN is %q — a production server pointed at a development database answers every health check while serving an empty site",
				why, c.SessionCookieDomain))
		}
	}

	// Removing CONTACT_EMAIL's default is only half the fix. main.go
	// interpolates this into the MusicBrainz/Nominatim User-Agent
	// unconditionally, so an empty value sends
	// "ConcertFinder/1.0 (+https://example.com; )" — and the sanction for a
	// User-Agent they cannot act on is a block, which arrives as silence
	// rather than as an error we raise. Load stays permissive for tests and
	// half-configured checkouts; this is where a real boot is refused.
	if strings.TrimSpace(c.ContactEmail) == "" {
		errs = append(errs, errors.New(
			"CONTACT_EMAIL is required — it is the operator contact shown on /privacy and /terms and the address in the MusicBrainz/Nominatim User-Agent, and both fail silently when it is empty"))
	}

	// The review code is checked by the same rule as every mailed code, so
	// one that is not six digits is refused by the code endpoint before it is
	// ever compared -- the reviewer is told "invalid or expired" and nothing
	// here would say why. A malformed address can never match a normalized
	// one, with the same result.
	if c.ReviewLoginCode != "" && !isSixDigits(c.ReviewLoginCode) {
		errs = append(errs, errors.New(
			"REVIEW_LOGIN_CODE must be exactly six digits — the sign-in code endpoint refuses anything else, so App Review would be locked out with no error on our side"))
	}
	if c.ReviewLoginEmail != "" {
		if a, err := mail.ParseAddress(c.ReviewLoginEmail); err != nil || !strings.EqualFold(a.Address, c.ReviewLoginEmail) {
			errs = append(errs, errors.New(
				"REVIEW_LOGIN_EMAIL must be a bare email address — anything else never matches a sign-in request, so App Review would be locked out with no error on our side"))
		}
	}

	if c.EmailDeliveryMode == "smtp" {
		if c.SMTPHost == "" {
			errs = append(errs, errors.New("SMTP_HOST is required when EMAIL_DELIVERY_MODE=smtp"))
		}
		if c.SMTPFrom == "" {
			errs = append(errs, errors.New("SMTP_FROM is required when EMAIL_DELIVERY_MODE=smtp"))
		}
	}

	// APNs is all-or-nothing. A partial set is the dangerous state: push.New
	// refuses it, the push worker wires up with a nil client and no-ops, and
	// every notification is silently dropped while every other job runs
	// normally. Nothing in the logs distinguishes that from "no user has
	// opted in yet".
	apns := []struct{ name, val string }{
		{"APNS_KEY_ID", c.APNSKeyID},
		{"APNS_TEAM_ID", c.APNSTeamID},
		{"APNS_BUNDLE_ID", c.APNSBundleID},
		{"APNS_P8_KEY", c.APNSP8Key},
	}
	set, missing := 0, []string{}
	for _, v := range apns {
		if strings.TrimSpace(v.val) != "" {
			set++
		} else {
			missing = append(missing, v.name)
		}
	}
	if set > 0 && len(missing) > 0 {
		errs = append(errs, fmt.Errorf(
			"APNs is partially configured: %s missing. Push would wire up and then silently drop every notification — set all four or none",
			strings.Join(missing, ", ")))
	}
	// Empty is not checked: Load always defaults it, so an empty value here
	// means a hand-built Config (tests, half-configured checkouts) rather
	// than a deployment that set it wrong. Parsing is push's, so the accepted
	// spellings cannot drift from what the client will actually do with them.
	if c.APNSEnvironment != "" {
		if _, err := push.ParseEnvironments(c.APNSEnvironment); err != nil {
			errs = append(errs, fmt.Errorf(
				"APNS_ENVIRONMENT names which environments the APNs key is authorized for: %w", err))
		}
	}

	// Sign in with Apple is all-or-nothing for the same reason as APNs.
	appleSet := []struct{ name, val string }{
		{"APPLE_TEAM_ID", c.AppleTeamID},
		{"APPLE_SERVICES_ID", c.AppleServicesID},
		{"APPLE_SIGNIN_KEY_ID", c.AppleKeyID},
		{"APPLE_SIGNIN_P8_KEY", c.AppleP8Key},
	}
	set, missing = 0, nil
	for _, v := range appleSet {
		if strings.TrimSpace(v.val) != "" {
			set++
		} else {
			missing = append(missing, v.name)
		}
	}
	if set > 0 && len(missing) > 0 {
		errs = append(errs, fmt.Errorf(
			"Sign in with Apple is partially configured: %s missing. The routes would mount and then fail every sign-in — set all four or none",
			strings.Join(missing, ", ")))
	}

	// The universal link must live on the domain the AASA file is served
	// from, or iOS will not hand the redirect to the app: it fetches the
	// association from the link's own host. A mismatch ends the login in
	// Safari on a page that bounces to the feed, with the app still waiting.
	if c.MobileCallbackURL != "" {
		switch base := hostOf(c.SiteBaseURL); {
		case !strings.HasPrefix(c.MobileCallbackURL, "https://"):
			errs = append(errs, fmt.Errorf(
				"MOBILE_CALLBACK_URL must be https (got %q) — iOS only claims universal links over TLS",
				c.MobileCallbackURL))
		case base != "" && !strings.EqualFold(hostOf(c.MobileCallbackURL), base):
			errs = append(errs, fmt.Errorf(
				"MOBILE_CALLBACK_URL host (%q) differs from SITE_BASE_URL host (%q) — iOS fetches apple-app-site-association from the link's own domain, so the redirect would open Safari instead of the app",
				hostOf(c.MobileCallbackURL), base))
		}
		if c.IOSAppID == "" {
			errs = append(errs, errors.New(
				"MOBILE_CALLBACK_URL is set but IOS_APP_ID is empty — apple-app-site-association would 404 and the universal link would never reach the app"))
		}
	}
	return errs
}

// hostOf extracts the hostname from either a bare domain or a full URL,
// dropping scheme, path and port. Returns "" for the empty string.
func hostOf(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return ""
	}
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	s, _, _ = strings.Cut(s, "/")
	if host, _, err := net.SplitHostPort(s); err == nil {
		return host
	}
	return s
}

// devDatabaseReason explains why a Postgres DSN looks like a development
// database, or returns "" if it does not. It parses with pgconn — the parser
// the pool itself uses — rather than net/url, so keyword/value DSNs, multi-host
// URLs and a host-less "postgres:///db" (which pgx fills in as localhost or a
// unix socket) are judged by what pgx would actually dial. A DSN pgconn cannot
// parse is left alone: the pool fails on it at startup, loudly, by itself.
func devDatabaseReason(dsn string) string {
	pc, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return ""
	}
	// The host is checked first because it is the more telling reason — the
	// compose dev DSN fails both — and because pgconn never uses TLS on a unix
	// socket, so a socket would otherwise only ever be reported as plaintext.
	hosts := []string{pc.Host}
	for _, fb := range pc.Fallbacks {
		hosts = append(hosts, fb.Host)
	}
	for _, h := range hosts {
		switch {
		case strings.HasPrefix(h, "/"):
			return fmt.Sprintf("points at a local unix socket (%s)", h)
		case strings.EqualFold(h, "db"):
			return `points at the compose "db" service`
		case isLoopbackHost(h):
			return fmt.Sprintf("points at %s", h)
		}
	}
	if pc.TLSConfig == nil {
		// sslmode=disable, or allow (which tries plaintext first). Neon is
		// across the public internet; ?sslmode=require is what stands in for
		// the rds.force_ssl parameter group.
		return "does not require TLS (sslmode=disable or allow)"
	}
	return ""
}

// isLoopbackHost reports whether a domain or URL refers to the local machine.
func isLoopbackHost(s string) bool {
	switch hostOf(s) {
	case "localhost", "127.0.0.1", "::1", "[::1]":
		return true
	}
	return false
}

// boolEnv parses a boolean environment variable with an explicit default.
// It exists because the older `== "1" || EqualFold("true")` spelling can only
// express a default of false: with it, "unset" and "set to false" are the same
// value, which is unusable for a setting whose safe default is on.
func boolEnv(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	// An unparseable value keeps the default rather than silently reading as
	// false. For a gate that defaults on, a typo must not open it.
	return def
}

func intEnv(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v >= 0 {
		return v
	}
	return def
}

// maxOnSaleReminderHours is a week.
const maxOnSaleReminderHours = 168

// parseReminderHours reads ON_SALE_REMINDER_HOURS. Empty is 0, off. Like
// parseWeekday, anything that is not 0 to 168 is an error rather than a silent
// default: a typo must neither switch mail on nor leave it off unnoticed.
func parseReminderHours(raw string) (int, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > maxOnSaleReminderHours {
		return 0, fmt.Errorf("ON_SALE_REMINDER_HOURS must be a whole number of hours from 1 to %d, or 0 or unset for no reminders, got %q", maxOnSaleReminderHours, raw)
	}
	return n, nil
}

// hourEnv is intEnv clamped to a valid hour. An out-of-range value falls back
// to the default rather than being passed through: time.Date would happily
// normalize hour 25 into the next day, silently moving a job.
// parseWeekday reads a day name: the full English name or its first three
// letters, any case ("thu", "Thursday"). Empty means def. Anything else is an
// error rather than a silent default, unlike hourEnv: a typo'd weekday that
// quietly fell back would send the digest on a day nobody chose, and nothing
// would say why.
func parseWeekday(raw string, def time.Weekday) (time.Weekday, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return def, nil
	}
	for d := time.Sunday; d <= time.Saturday; d++ {
		name := strings.ToLower(d.String())
		if v == name || v == name[:3] {
			return d, nil
		}
	}
	return def, fmt.Errorf("DIGEST_WEEKDAY must be a day of the week such as thu or thursday, got %q", raw)
}

func hourEnv(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v >= 0 && v <= 23 {
		return v
	}
	return def
}

// MinScanDigestGapHours is how far the digest must trail the daily scan on the
// day it runs.
// The scan fanout smears its per-user jobs across jobs.SpreadWindow (60min),
// each job may run for jobs.ScanBudget (5min), and a failed one retries at
// attempt x 4min up to jobs.ScanMaxAttempts — roughly 90 minutes worst case.
// Two hours clears that.
//
// Under-shooting this doesn't fail loudly: the digest reads whatever snapshot
// exists, so it just describes the previous day's scan forever.
const MinScanDigestGapHours = 2

// ScanDigestGapHours returns how many hours after the daily scan the digest
// runs. Modular, so a scan at 23:00 with a digest at 01:00 reads as a 2-hour
// gap rather than a negative one.
func (c Config) ScanDigestGapHours() int {
	return ((c.DailyDigestHourUTC - c.DailyScanHourUTC) + 24) % 24
}

// isSixDigits mirrors the code endpoint's own check (auth.isSixDigits), which
// this package cannot import.
func isSixDigits(s string) bool {
	if len(s) != 6 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// AppleEnabled reports whether Sign in with Apple is configured. Validate
// has already refused a partial set, so one field stands for all four.
func (c Config) AppleEnabled() bool {
	return c.AppleTeamID != "" && c.AppleServicesID != "" && c.AppleKeyID != "" && strings.TrimSpace(c.AppleP8Key) != ""
}
