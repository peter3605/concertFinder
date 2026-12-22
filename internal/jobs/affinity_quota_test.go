package jobs

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/affinity"
	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/spotify"
)

// The snooze length: whole duration until the client will send again, and
// never so short that a lapsed window turns the job into a tight loop.
func TestQuotaSnooze(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		until time.Time
		want  time.Duration
	}{
		{"an hour out", now.Add(time.Hour), time.Hour},
		{"window already lapsed", time.Time{}, minQuotaSnooze},
		{"seconds away", now.Add(5 * time.Second), minQuotaSnooze},
	} {
		if got := quotaSnooze(tc.until, now); got != tc.want {
			t.Errorf("%s: snooze %v, want %v", tc.name, got, tc.want)
		}
	}
}

// spotifyQuotaWire answers the token refresh, and answers the Web API with a
// quota refusal for any URL containing one of quotaPaths, a 500 for any
// containing failPaths, and an ordinary page otherwise.
type spotifyQuotaWire struct {
	quotaPaths, failPaths []string
}

func (s *spotifyQuotaWire) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(code int, body string, h http.Header) (*http.Response, error) {
		if h == nil {
			h = http.Header{}
		}
		h.Set("Content-Type", "application/json")
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	u := r.URL.String()
	if strings.Contains(u, "accounts.spotify.com") {
		return reply(200, `{"access_token":"at","token_type":"Bearer","expires_in":3600}`, nil)
	}
	for _, p := range s.quotaPaths {
		if strings.Contains(u, p) {
			return reply(429, `{"error":{"status":429,"reason":"QUOTA_EXCEEDED"}}`,
				http.Header{"Retry-After": []string{"1800"}})
		}
	}
	for _, p := range s.failPaths {
		if strings.Contains(u, p) {
			return reply(500, `{"error":"boom"}`, nil)
		}
	}
	switch {
	case strings.Contains(u, "/me/following"):
		return reply(200, `{"artists":{"items":[{"id":"fresh","name":"Fresh"}]}}`, nil)
	case strings.Contains(u, "/me/top/artists"):
		return reply(200, `{"items":[{"id":"fresh","name":"Fresh"}]}`, nil)
	}
	return reply(200, `{"items":[]}`, nil)
}

func insertAffinityQuotaUser(t *testing.T, pool *pgxpool.Pool, key []byte) uuid.UUID {
	t.Helper()
	ct, nonce, err := auth.EncryptToken(key, []byte("refresh-token"))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce)
VALUES ($1, $2, 'Quota Test', $3, $4)`, id, "quota-"+id.String(), ct, nonce); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, id)
	})
	return id
}

// A refresh refused by Spotify's quota snoozes until the client will send
// again, rather than failing (which would spend one of AffinityMaxAttempts
// per refusal and discard a refresh able to succeed later), and leaves a
// fresh stored profile exactly as it was rather than replacing it with
// whatever got through before the quota ran out.
//
// The last case is the control: a source failing for a reason other than the
// quota is the case the partial-hydration rule exists for, so there the
// thinner profile is still written and the job succeeds.
func TestRefreshAffinitySnoozesOnQuota(t *testing.T) {
	pool := emailTestPool(t)
	ctx := context.Background()
	key := make([]byte, 32)

	for _, tc := range []struct {
		name        string
		wire        *spotifyQuotaWire
		stored      bool
		wantSnooze  bool
		wantKept    bool // stored profile untouched
		wantProfile bool // a profile exists afterwards
	}{
		{"every source refused, profile stored", &spotifyQuotaWire{quotaPaths: []string{"api.spotify.com"}}, true, true, true, true},
		{"every source refused, nothing stored", &spotifyQuotaWire{quotaPaths: []string{"api.spotify.com"}}, false, true, false, false},
		{"some sources refused, profile stored", &spotifyQuotaWire{quotaPaths: []string{"/me/tracks", "/me/albums"}}, true, true, true, true},
		{"control: a 500, not the quota", &spotifyQuotaWire{failPaths: []string{"/me/tracks"}}, true, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := insertAffinityQuotaUser(t, pool, key)
			const storedBlob = `[{"id":"stored","name":"Stored","score":1}]`
			if tc.stored {
				if _, err := db.SaveAffinityProfile(ctx, pool, id, []byte(storedBlob)); err != nil {
					t.Fatalf("seed profile: %v", err)
				}
			}
			before := readProfile(t, pool, id)

			hc := &http.Client{Transport: tc.wire}
			client := spotify.NewClient(hc)
			svc := &affinity.Service{
				Pool:    pool,
				Tokens:  &auth.TokenService{Pool: pool, EncKey: key, ClientID: "test", HTTPClient: hc},
				Spotify: client,
				TTL:     24 * time.Hour,
			}
			w := &RefreshAffinityWorker{Pool: pool, Affinity: svc}
			err := w.Work(ctx, &river.Job[RefreshAffinityArgs]{JobRow: &rivertype.JobRow{}, Args: RefreshAffinityArgs{UserID: id}})

			var snooze *rivertype.JobSnoozeError
			switch {
			case tc.wantSnooze && !errors.As(err, &snooze):
				t.Fatalf("Work = %v, want a snooze", err)
			case tc.wantSnooze:
				// Retry-After was 1800s: the snooze waits as long as the
				// client will, give or take the time the test took.
				if snooze.Duration < 29*time.Minute || snooze.Duration > 30*time.Minute {
					t.Errorf("snoozed %v, want ~30m (the Retry-After)", snooze.Duration)
				}
			case err != nil:
				t.Fatalf("Work = %v, want success", err)
			}

			after := readProfile(t, pool, id)
			if tc.wantKept && after != before {
				t.Errorf("stored profile changed:\n before %s\n after  %s", before, after)
			}
			if !tc.wantKept && tc.stored && after == before {
				t.Errorf("profile was not rewritten, want the partial profile saved")
			}
			if tc.wantProfile != (after != "") {
				t.Errorf("profile present = %v, want %v", after != "", tc.wantProfile)
			}
		})
	}
}

// readProfile returns the stored artists and computed_at as one string, or ""
// when there is no row; equal strings mean the row was not touched.
func readProfile(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) string {
	t.Helper()
	var s string
	err := pool.QueryRow(context.Background(),
		`SELECT artists::text || ' @ ' || computed_at::text FROM affinity_profiles WHERE user_id = $1`, id).Scan(&s)
	if errors.Is(err, db.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatalf("read profile: %v", err)
	}
	return s
}
