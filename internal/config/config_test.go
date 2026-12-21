package config

import (
	"testing"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/spotify"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// loadDefaults runs Load() with only the required vars set, so the assertions
// below describe the shipped defaults rather than whatever is in the
// developer's environment.
func loadDefaults(t *testing.T) *Config {
	t.Helper()
	for _, k := range []string{
		"RATE_CAP_TM_PER_USER_DAILY",
		"CONCERT_CACHE_TTL_HOURS",
		"PHASE2_FALLBACK_BUDGET_SECONDS",
		"PHASE2_FALLBACK_CONCURRENCY",
		"DAILY_AFFINITY_HOUR_UTC",
		"DAILY_SCAN_HOUR_UTC",
		"DAILY_DIGEST_HOUR_UTC",
		"DAILY_JANITOR_HOUR_UTC",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("DATABASE_URL", "postgres://x/y")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

// A per-user daily cap below the cost of a COLD scan means a new user can
// never cover their own profile: the scan spends the whole allowance partway
// through and reports itself incomplete. Neither failure this has had raises
// an error — both present as a concert list quietly holding a fraction of the
// shows it should.
//
// Measured against artists x CallsPerArtistColdScan, not against the artist
// count. That distinction is the entire point of this test now: the earlier
// version compared against MaxScoredArtists alone, which is the WARM cost, so
// it passed a 250 cap that covered 125 of 200 artists. Ticketmaster
// resolution is two-stage and a first-ever scan pays for both stages.
//
// Ticketmaster alone, deliberately: only Ticketmaster exhaustion makes a scan
// incomplete (rate.Reservations.PrimaryExhausted, CF-B30).
func TestDailyCapsCoverAColdScan(t *testing.T) {
	cfg := loadDefaults(t)
	coldScanCost := spotify.MaxScoredArtists * ticketmaster.CallsPerArtistColdScan
	for _, c := range []struct {
		name string
		cap  int
	}{
		{"ticketmaster", cfg.RateCapTMPerUserDaily},
	} {
		if c.cap > 0 && c.cap < coldScanCost {
			t.Errorf("%s daily cap %d is below the cold-scan cost (%d artists x %d calls = %d): "+
				"a new user could never cover their profile on their first day",
				c.name, c.cap, spotify.MaxScoredArtists,
				ticketmaster.CallsPerArtistColdScan, coldScanCost)
		}
	}
}

// A new user's first day is a cold scan and, very often, a second scan when
// they say where they live: a different location_key, so a different
// snapshot. That second scan is warm (resolutions are cached by the first),
// so it costs one events call per artist. With the default at 500 it got ~100
// permits, came back complete=false and locked refresh until midnight UTC, so
// the default has to cover both. Checked against the shipped default only:
// an operator who overrides the cap lower is warned at startup about the
// cold scan, which is the part that is never recoverable the same day.
func TestDefaultTMCapCoversAColdScanPlusALocationChange(t *testing.T) {
	cfg := loadDefaults(t)
	coldScan := spotify.MaxScoredArtists * ticketmaster.CallsPerArtistColdScan
	locationChange := spotify.MaxScoredArtists // warm: one events call per artist
	if need := coldScan + locationChange; cfg.RateCapTMPerUserDaily < need {
		t.Errorf("default TM daily cap %d is below a cold scan (%d) plus one location change (%d) = %d: "+
			"the scan a new user starts by naming their city would come back incomplete",
			cfg.RateCapTMPerUserDaily, coldScan, locationChange, need)
	}
}

// The cache is what keeps a user's daily cost well under their cap. If it
// expired several times a day, each expiry would cost a fresh call per
// artist and the caps above would stop being sufficient.
func TestCacheTTLOutlivesTheSWRRefreshWindow(t *testing.T) {
	cfg := loadDefaults(t)
	ttlHours := cfg.ConcertCacheTTLHours
	if ttlHours == 0 {
		ttlHours = int(concerts.DefaultCacheTTL.Hours())
	}
	if ttlHours < cfg.SnapshotStaleAfterHours {
		t.Errorf("cache TTL (%dh) is shorter than the snapshot staleness window (%dh): "+
			"every SWR refresh would spend fresh upstream quota",
			ttlHours, cfg.SnapshotStaleAfterHours)
	}
}

// The janitor deletes concert_cache rows older than 7 days. If the TTL ever
// exceeded that, the janitor would be evicting rows the search layer still
// considers live.
func TestCacheTTLIsShorterThanJanitorRetention(t *testing.T) {
	const janitorRetentionHours = 7 * 24
	cfg := loadDefaults(t)
	ttlHours := cfg.ConcertCacheTTLHours
	if ttlHours == 0 {
		ttlHours = int(concerts.DefaultCacheTTL.Hours())
	}
	if ttlHours >= janitorRetentionHours {
		t.Errorf("cache TTL (%dh) meets or exceeds janitor retention (%dh): "+
			"the janitor would prune entries the search layer still trusts",
			ttlHours, janitorRetentionHours)
	}
}

func TestFallbackConcurrencyDefaultsToOne(t *testing.T) {
	// The fallback resolvers share one 1 req/sec turnstile each, so admitting
	// more than one scan divides throughput without shrinking any scan's
	// budget.
	if cfg := loadDefaults(t); cfg.Phase2FallbackConcurrency != 1 {
		t.Errorf("Phase2FallbackConcurrency = %d, want 1", cfg.Phase2FallbackConcurrency)
	}
}

// The digest reads the snapshot the nightly scan writes. Scheduled too close
// together, it reads yesterday's — silently, since a stale snapshot is still
// a valid one. The gap has to clear the scan fanout's 60-minute spread plus
// the per-job budget and retries.
func TestDigestRunsFarEnoughAfterTheScan(t *testing.T) {
	cfg := loadDefaults(t)
	if gap := cfg.ScanDigestGapHours(); gap < MinScanDigestGapHours {
		t.Errorf("digest runs %dh after the scan (scan %02d:00, digest %02d:00), want >= %dh: "+
			"every digest would describe the previous day's scan",
			gap, cfg.DailyScanHourUTC, cfg.DailyDigestHourUTC, MinScanDigestGapHours)
	}
}

// The gap is modular, so a scan late in the day with a digest after midnight
// is two hours apart rather than negative twenty-two.
func TestScanDigestGapWrapsAroundMidnight(t *testing.T) {
	cfg := Config{DailyScanHourUTC: 23, DailyDigestHourUTC: 1}
	if got := cfg.ScanDigestGapHours(); got != 2 {
		t.Errorf("23:00 -> 01:00 gap = %d, want 2", got)
	}
}

// An hour outside 0-23 must fall back to the default. time.Date normalizes
// hour 25 into the next day, so passing it through would quietly move a job
// to a time nobody chose.
func TestOutOfRangeHourFallsBackToDefault(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x/y")
	t.Setenv("DAILY_SCAN_HOUR_UTC", "25")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DailyScanHourUTC != 7 {
		t.Errorf("DailyScanHourUTC = %d, want the 7 default", cfg.DailyScanHourUTC)
	}
}

// The invite gate defaults ON, and that is the whole point of it: a
// deployment that sets nothing is gated rather than open. Both directions of
// a wrong default here are silent, and this is the recoverable one -- an
// ungated deployment spends the shared Ticketmaster allowance and presents to
// everyone as a half-empty feed, whereas a gated one presents to one person
// as a message asking for a code.
func TestInviteGateDefaultsOn(t *testing.T) {
	// Cleared explicitly: loadDefaults does not clear this one, because the
	// two tests below need to set it and loadDefaults would overwrite them.
	t.Setenv("INVITE_REQUIRED", "")
	if cfg := loadDefaults(t); !cfg.InviteRequired {
		t.Error("InviteRequired = false with nothing set, want true")
	}
}

func TestInviteGateCanBeTurnedOff(t *testing.T) {
	// Turning it off has to be possible and has to take an explicit value --
	// this is the switch an operator flips once the account cap has room.
	for _, off := range []string{"0", "false", "FALSE", "no", "off"} {
		t.Setenv("INVITE_REQUIRED", off)
		if cfg := loadDefaults(t); cfg.InviteRequired {
			t.Errorf("INVITE_REQUIRED=%q left the gate on", off)
		}
	}
}

// SPOTIFY_MAX_USERS defaults to 5. Spotify's Personal tier admits the app's
// owner plus up to five other accounts, and the default counts the owner's
// own account among the five. Zero is a real cap ("no new Spotify accounts")
// rather than "unlimited". A negative or unparseable value keeps the default
// instead of disabling it.
func TestSpotifyMaxUsers(t *testing.T) {
	for v, want := range map[string]int{"": 5, "3": 3, "0": 0, "-1": 5, "lots": 5} {
		t.Setenv("SPOTIFY_MAX_USERS", v)
		if got := loadDefaults(t).SpotifyMaxUsers; got != want {
			t.Errorf("SPOTIFY_MAX_USERS=%q -> %d, want %d", v, got, want)
		}
	}
}

// SPOTIFY_MAX_CONCURRENCY bounds in-flight Spotify requests process-wide.
// Unlike SPOTIFY_MAX_USERS, zero is not a meaningful value -- no slots would
// deadlock every Spotify call -- so it, and anything unparseable, means the
// default rather than "unlimited", which is the burst the bound exists to stop.
func TestSpotifyMaxConcurrency(t *testing.T) {
	for v, want := range map[string]int{"": 4, "1": 1, "8": 8, "0": 4, "-2": 4, "many": 4} {
		t.Setenv("SPOTIFY_MAX_CONCURRENCY", v)
		if got := loadDefaults(t).SpotifyMaxConcurrency; got != want {
			t.Errorf("SPOTIFY_MAX_CONCURRENCY=%q -> %d, want %d", v, got, want)
		}
	}
}

// A value nobody can parse keeps the default rather than reading as false.
// For a gate that defaults on, a typo must not open it.
func TestUnparseableInviteFlagKeepsTheGateOn(t *testing.T) {
	for _, junk := range []string{"maybe", "ye", "2", "-"} {
		t.Setenv("INVITE_REQUIRED", junk)
		if cfg := loadDefaults(t); !cfg.InviteRequired {
			t.Errorf("INVITE_REQUIRED=%q opened the gate", junk)
		}
	}
}

// Songkick was removed (CF-B40). The parameter stays in SSM until Peter
// deletes it, so a deployment still carrying the old key and caps must load
// and validate exactly as one without them.
func TestLeftoverSongkickSettingsChangeNothing(t *testing.T) {
	errs := func(c *Config) []string {
		var out []string
		for _, e := range c.Validate() {
			if e != nil {
				out = append(out, e.Error())
			}
		}
		return out
	}
	before := errs(loadDefaults(t))

	t.Setenv("SONGKICK_API_KEY", "left-over")
	t.Setenv("RATE_CAP_SONGKICK_PER_USER_DAILY", "100")
	t.Setenv("RATE_CAP_SONGKICK_ACCOUNT_DAILY", "5000")
	c, err := Load()
	if err != nil {
		t.Fatalf("Load with leftover Songkick settings: %v", err)
	}
	after := errs(c)
	if len(before) != len(after) {
		t.Fatalf("Validate changed with leftovers: before %v, after %v", before, after)
	}
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("Validate error %d changed: %q -> %q", i, before[i], after[i])
		}
	}
}
