package jobs

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/affinity"
	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/spotify"
)

// A scan whose affinity profile has to be computed while Spotify's quota is
// used up snoozes until the client will send again (CF-B36). Before, the
// quota error failed the scan, river retried it twice inside the same quota
// window, and the scan was discarded with nothing written.
//
// What each case pins:
//   - the job returns a snooze of the client's window (Retry-After 1800s),
//     never an error, which would spend one of ScanMaxAttempts;
//   - no snapshot is ever written complete = true, and a snapshot that
//     already exists keeps its concerts, computed_at and complete flag;
//   - the snapshot carries a retry_after at the snooze's end, so the read
//     path reports the wait rather than "refreshing" for an hour, and a later
//     retry_after already on it is not shortened;
//   - with picks, the scan snoozes too rather than writing a picks-only feed,
//     and searches nothing (Deps is never built);
//   - control: an affinity failure that is not the quota still fails the
//     scan, and writes nothing.
func TestScanSnoozesOnSpotifyQuota(t *testing.T) {
	pool := emailTestPool(t)
	ctx := context.Background()
	key := make([]byte, 32)
	loc := concerts.Location{Latitude: 40.7128, Longitude: -74.006, RadiusMiles: 25}
	quota := &spotifyQuotaWire{quotaPaths: []string{"api.spotify.com"}}
	broken := &spotifyQuotaWire{failPaths: []string{"api.spotify.com"}}

	type existing struct {
		retryAfter time.Duration // from now; 0 = none
	}
	for _, tc := range []struct {
		name       string
		wire       *spotifyQuotaWire
		picks      bool
		snap       *existing
		wantSnooze bool
		// wantRetryAfter is how far out the snapshot's retry_after should
		// sit after the job; 0 = no snapshot expected at all.
		wantRetryAfter time.Duration
	}{
		{"no snapshot yet: snooze and record the wait", quota, false, nil, true, 30 * time.Minute},
		{"existing feed: snooze and keep it", quota, false, &existing{}, true, 30 * time.Minute},
		{"existing later retry_after is not shortened", quota, false, &existing{retryAfter: 6 * time.Hour}, true, 6 * time.Hour},
		{"with picks: snoozes rather than scanning picks only", quota, true, &existing{}, true, 30 * time.Minute},
		{"control: a 500, not the quota, still fails the scan", broken, false, nil, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := insertAffinityQuotaUser(t, pool, key)
			if tc.picks {
				if _, err := db.AddArtistPick(ctx, pool, id, db.ArtistPick{AttractionID: "K8vZ917_cB0", Name: "Picked"}); err != nil {
					t.Fatalf("add pick: %v", err)
				}
			}
			locKey := LocationKey(loc)
			var before db.ConcertSnapshot
			if tc.snap != nil {
				before = db.ConcertSnapshot{
					UserID:      id,
					LocationKey: locKey,
					DedupKeys:   []string{"kept-a", "kept-b"},
					ComputedAt:  time.Now().Add(-8 * time.Hour).Truncate(time.Microsecond),
					Complete:    true,
				}
				if tc.snap.retryAfter != 0 {
					ra := time.Now().Add(tc.snap.retryAfter)
					before.RetryAfter = &ra
				}
				if err := upsertSnapshot(ctx, pool, before); err != nil {
					t.Fatalf("seed snapshot: %v", err)
				}
			}

			hc := &http.Client{Transport: tc.wire}
			svc := &affinity.Service{
				Pool:    pool,
				Tokens:  &auth.TokenService{Pool: pool, EncKey: key, ClientID: "test", HTTPClient: hc},
				Spotify: spotify.NewClient(hc),
				TTL:     24 * time.Hour,
			}
			w := &ScanConcertsWorker{
				Pool:     pool,
				Affinity: svc,
				// These users have no saved location (CF-B49).
				Fallback: FallbackLocation(loc),
				Deps: func() concerts.SearchDeps {
					t.Errorf("Deps built: the scan searched instead of waiting for the profile")
					return concerts.SearchDeps{}
				},
			}
			start := time.Now()
			err := w.Work(ctx, &river.Job[ScanConcertsArgs]{
				JobRow: &rivertype.JobRow{},
				Args:   ScanConcertsArgs{UserID: id, Latitude: loc.Latitude, Longitude: loc.Longitude, RadiusMiles: loc.RadiusMiles},
			})

			var snooze *rivertype.JobSnoozeError
			isSnooze := errors.As(err, &snooze)
			switch {
			case tc.wantSnooze && !isSnooze:
				t.Fatalf("Work = %v, want a snooze", err)
			case tc.wantSnooze:
				if snooze.Duration < 29*time.Minute || snooze.Duration > 30*time.Minute {
					t.Errorf("snoozed %v, want ~30m (the Retry-After)", snooze.Duration)
				}
				if snooze.Duration < minQuotaSnooze {
					t.Errorf("snoozed %v, below minQuotaSnooze", snooze.Duration)
				}
			case err == nil || isSnooze:
				t.Fatalf("Work = %v, want the affinity failure returned", err)
			}

			after, hit, err := db.GetConcertSnapshot(ctx, pool, id, locKey)
			if err != nil {
				t.Fatalf("read snapshot: %v", err)
			}
			if tc.wantRetryAfter == 0 {
				if hit {
					t.Fatalf("snapshot written: %+v, want none", after)
				}
				return
			}
			if !hit {
				t.Fatalf("no snapshot, want one carrying the wait")
			}
			if tc.snap == nil && after.Complete {
				t.Errorf("new snapshot complete = true with the profile missing")
			}
			if tc.snap != nil {
				if after.Complete != before.Complete || !after.ComputedAt.Equal(before.ComputedAt) || len(after.DedupKeys) != len(before.DedupKeys) {
					t.Errorf("existing snapshot changed: before %+v, after %+v", before, after)
				}
			}
			if after.RetryAfter == nil {
				t.Fatalf("retry_after not set")
			}
			want := start.Add(tc.wantRetryAfter)
			if d := after.RetryAfter.Sub(want); d < -time.Minute || d > time.Minute {
				t.Errorf("retry_after %v, want ~%v", after.RetryAfter, want)
			}
		})
	}
}

// A quota wait for a place that is no longer the user's has nothing to wait
// for: no row, and no snooze (CF-B49).
func TestScanDoesNotWaitOnSpotifyQuotaForARemovedPlace(t *testing.T) {
	pool := emailTestPool(t)
	ctx := context.Background()
	key := make([]byte, 32)
	loc := concerts.Location{Latitude: 40.7128, Longitude: -74.006, RadiusMiles: 25}
	id := insertAffinityQuotaUser(t, pool, key)
	hc := &http.Client{Transport: &spotifyQuotaWire{quotaPaths: []string{"api.spotify.com"}}}
	w := &ScanConcertsWorker{
		Pool: pool,
		Affinity: &affinity.Service{
			Pool:    pool,
			Tokens:  &auth.TokenService{Pool: pool, EncKey: key, ClientID: "test", HTTPClient: hc},
			Spotify: spotify.NewClient(hc),
			TTL:     24 * time.Hour,
		},
		Fallback: FallbackLocation{Latitude: 1, Longitude: 1, RadiusMiles: 25},
	}
	if err := w.Work(ctx, &river.Job[ScanConcertsArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   ScanConcertsArgs{UserID: id, Latitude: loc.Latitude, Longitude: loc.Longitude, RadiusMiles: loc.RadiusMiles},
	}); err != nil {
		t.Fatalf("Work = %v, want nil and no snooze", err)
	}
	if _, hit, err := db.GetConcertSnapshot(ctx, pool, id, LocationKey(loc)); err != nil || hit {
		t.Errorf("snapshot hit=%v err=%v, want no row", hit, err)
	}
}
