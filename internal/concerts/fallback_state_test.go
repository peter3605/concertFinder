package concerts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/peterho/concertfinder/internal/rate"
)

// summaryLine runs a one-artist scan and returns the "fallback summary"
// record it logged.
func summaryLine(t *testing.T, fb Fallbacker) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	d := statsDeps(t, fb)
	if _, err := Search(context.Background(), d, []Target{statsArtist(t)}, Location{RadiusMiles: 50}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) == nil && rec["msg"] == "fallback summary" {
			return rec
		}
	}
	t.Fatalf("no fallback summary logged; got:\n%s", buf.String())
	return nil
}

// The summary carries every field the operator reads. That it is logged with
// nothing eligible is TestFallbackSummaryLoggedWhenNoArtistIsEligible.
func TestFallbackSummaryCarriesEveryField(t *testing.T) {
	rec := summaryLine(t, &stubFallbacker{})
	for _, k := range []string{"eligible", "attempted", "produced_events", "skipped_no_budget", "total_artists"} {
		if _, ok := rec[k]; !ok {
			t.Errorf("fallback summary lacks %q", k)
		}
	}
	if _, ok := rec["songkick_unauthorized"]; ok {
		t.Error("fallback summary still carries songkick_unauthorized")
	}
}

// The artist in the test above does escalate (Ticketmaster has no attraction
// for it). A hand pick never escalates, so this scan has eligible = 0, and the
// summary must still be there to say so.
func TestFallbackSummaryLoggedWhenNoArtistIsEligible(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	fb := &stubFallbacker{}
	d := statsDeps(t, fb)
	pick := statsArtist(t)
	pick.AttractionID = pick.ID
	t.Cleanup(func() {
		_, _ = d.Pool.Exec(context.Background(), `DELETE FROM concert_cache WHERE position($1 in cache_key) > 0`, pick.AttractionID)
	})
	if _, err := Search(context.Background(), d, []Target{pick}, Location{RadiusMiles: 50}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if fb.calls != 0 {
		t.Fatalf("setup: the chain ran %d times, want a scan with nothing to escalate", fb.calls)
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) != nil || rec["msg"] != "fallback summary" {
			continue
		}
		if rec["eligible"] != 0.0 || rec["attempted"] != 0.0 || rec["total_artists"] != 1.0 {
			t.Errorf("summary = %v, want eligible 0, attempted 0, total_artists 1", rec)
		}
		return
	}
	t.Fatalf("no fallback summary logged; got:\n%s", buf.String())
}

// With Ticketmaster the only quota-tracked source, its refusal still reaches
// Search's caller as an incomplete, rate-capped scan, and the refused artist
// is not escalated to the fallback as if it had no shows (CFI-4).
func TestSearchTicketmasterRefusalIsIncomplete(t *testing.T) {
	fb := &stubFallbacker{}
	d := statsDeps(t, fb)
	ctx := context.Background()
	userID := uuid.New()
	if _, err := d.Pool.Exec(ctx, `INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce)
		VALUES ($1, $2, 'Test User', '\x00', '\x00')`, userID, "spotify-"+userID.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = d.Pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })

	// One permit for two unresolved artists: the second is refused.
	ledger := &rate.Ledger{Pool: d.Pool, Caps: rate.Caps{Ticketmaster: 1, TicketmasterAccount: 5000}}
	rs := ledger.ReserveAll(ctx, userID, 2)
	defer rs.Release(ctx)
	a, b := statsArtist(t), statsArtist(t)
	a.ID, b.ID = a.ID+"-a", b.ID+"-b"
	_, err := Search(rate.NewContext(ctx, rs), d, []Target{a, b}, Location{RadiusMiles: 50})
	var incomplete *IncompleteError
	if !errors.As(err, &incomplete) || !incomplete.RateCapped {
		t.Fatalf("err = %v, want a rate-capped IncompleteError", err)
	}
	if fb.calls != 1 {
		t.Errorf("chain ran %d times, want 1: a refused artist must not escalate", fb.calls)
	}
}
