// Package affinity orchestrates the load-or-compute affinity path: check the
// 24h DB cache, and on miss, refresh a Spotify access token, hydrate all
// affinity sources, score, and persist. Exposed as a Service so both the HTTP
// handler and the river-based background refresh use identical logic.
package affinity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/spotify"
)

const ComputeTimeout = 60 * time.Second

type Service struct {
	Pool    *pgxpool.Pool
	Tokens  *auth.TokenService
	Spotify *spotify.Client
	TTL     time.Duration // §7.3 = 24h
}

// User is what LoadOrCompute needs; a tiny subset of auth.CurrentUser so
// callers outside the request context (background jobs) can supply it.
type User struct {
	ID            uuid.UUID
	SpotifyUserID string
}

// LoadOrCompute returns the caller's affinity profile, computing on cache miss.
func (s *Service) LoadOrCompute(ctx context.Context, u User) (artists []spotify.ScoredArtist, computedAt time.Time, cached bool, err error) {
	if blob, ts, ok, err := db.LoadFreshAffinityProfile(ctx, s.Pool, u.ID, s.TTL); err != nil {
		return nil, time.Time{}, false, fmt.Errorf("load affinity: %w", err)
	} else if ok {
		if err := json.Unmarshal(blob, &artists); err != nil {
			return nil, time.Time{}, false, fmt.Errorf("decode affinity: %w", err)
		}
		return artists, ts, true, nil
	}
	artists, err = s.Compute(ctx, u)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	return artists, time.Now(), false, nil
}

// LoadCached returns the persisted profile when one is inside the TTL, and
// reports whether there was one. It never computes.
//
// That is the whole point of it: the SWR concerts read wants the profile to
// annotate a feed it is about to return, and LoadOrCompute would turn that
// read into a six-endpoint Spotify fan-out with a 60s timeout — on the
// request the frontend polls every 10s. A missing profile here means one
// fewer line on a card, which is the correct thing to trade.
func (s *Service) LoadCached(ctx context.Context, userID uuid.UUID) ([]spotify.ScoredArtist, bool, error) {
	blob, _, ok, err := db.LoadFreshAffinityProfile(ctx, s.Pool, userID, s.TTL)
	if err != nil {
		return nil, false, fmt.Errorf("load affinity: %w", err)
	}
	if !ok {
		return nil, false, nil
	}
	var artists []spotify.ScoredArtist
	if err := json.Unmarshal(blob, &artists); err != nil {
		return nil, false, fmt.Errorf("decode affinity: %w", err)
	}
	return artists, true, nil
}

// ReasonsFor is LoadCached plus Reasons: artist ID to the one line explaining
// why that artist is in the user's feed. An empty map is a perfectly good
// answer and is what every failure returns.
func (s *Service) ReasonsFor(ctx context.Context, userID uuid.UUID) (map[string]string, error) {
	artists, ok, err := s.LoadCached(ctx, userID)
	if err != nil || !ok {
		return nil, err
	}
	return Reasons(artists), nil
}

// Compute forces a fresh computation and persists the result. An account that
// disconnected while it ran gets auth.ErrSpotifyDisconnected and no artists
// (CF-B50), so nothing is built from a profile that was not stored.
func (s *Service) Compute(ctx context.Context, u User) ([]spotify.ScoredArtist, error) {
	cctx, cancel := context.WithTimeout(ctx, ComputeTimeout)
	defer cancel()
	accessToken, err := s.Tokens.AccessTokenFor(cctx, u.ID)
	if err != nil {
		return nil, fmt.Errorf("access token: %w", err)
	}
	// Partial hydration is usable: HydrateSources only reports an error set
	// with no data at all when *every* source failed. A profile built from
	// five of six signals is worth persisting — the alternative is no feed.
	sources, hydrateErrs := s.Spotify.HydrateSources(cctx, accessToken, u.SpotifyUserID)
	if len(hydrateErrs) > 0 {
		slog.Warn("affinity: some sources failed to hydrate",
			"user", u.ID, "failed", len(hydrateErrs), "errs", errors.Join(hydrateErrs...))
	}
	// A profile thinned by a used-up quota is not a profile to keep. The
	// partial-hydration rule above exists for sources that are broken for
	// this user; QUOTA_EXCEEDED says nothing about the user, only that the
	// app's account-level Spotify allowance is spent for now. Overwriting a
	// good profile with whatever got through before the quota ran out would
	// trade a complete profile for a thinner one, and keep the thinner one
	// for the full TTL, purely because of when the refresh happened to run.
	// So when every failure was the quota and a fresh profile is already
	// stored, leave that profile untouched and report the quota, which the
	// refresh worker turns into a snooze until Spotify will answer again.
	//
	// Only when *every* failure was the quota: a source failing for any other
	// reason is the case the partial rule was written for, and that rule
	// still applies. And only over a fresh profile: an expired one is not
	// read by anything, so a partial profile replacing it is still the
	// better answer than none.
	if quotaOnly(hydrateErrs) {
		_, _, fresh, err := db.LoadFreshAffinityProfile(ctx, s.Pool, u.ID, s.TTL)
		if err != nil {
			return nil, fmt.Errorf("load affinity: %w", err)
		}
		if fresh {
			return nil, fmt.Errorf("hydrate: kept stored profile: %w", spotify.ErrQuotaExceeded)
		}
	}
	artists := spotify.ScoreArtists(sources)
	if len(artists) == 0 {
		// No signal at all. Persisting this would cache an empty profile for
		// the full 24h TTL and hand the scan worker nothing to search.
		return nil, fmt.Errorf("hydrate: no affinity signal: %w", errors.Join(hydrateErrs...))
	}
	blob, err := json.Marshal(artists)
	if err != nil {
		return nil, fmt.Errorf("marshal: %w", err)
	}
	saved, err := db.SaveAffinityProfile(ctx, s.Pool, u.ID, blob)
	if err != nil {
		return artists, fmt.Errorf("save: %w", err)
	}
	if !saved {
		return nil, fmt.Errorf("save: %w", auth.ErrSpotifyDisconnected)
	}
	return artists, nil
}

// quotaOnly reports whether hydration failed and every failure was Spotify's
// QUOTA_EXCEEDED. No failures at all is false: a complete profile is always
// worth saving.
func quotaOnly(errs []error) bool {
	if len(errs) == 0 {
		return false
	}
	for _, err := range errs {
		if !errors.Is(err, spotify.ErrQuotaExceeded) {
			return false
		}
	}
	return true
}
