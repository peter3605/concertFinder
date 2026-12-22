package http

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/jobs"
	"github.com/peterho/concertfinder/internal/rate"
	"github.com/peterho/concertfinder/internal/testdb"
)

// CF-B42 through the real ScanConcertsWorker and a real (insert-only) River
// client: what internal/jobs' alert tests cannot see is whether Work hands the
// alert step the right completeness, place and targets.
func TestPickAlertThroughTheRealScan(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	loc := concerts.Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50}
	at := func(venue string, days int) tmShow {
		return tmShow{artist: "Geese", venue: venue, city: "Washington", lat: loc.Latitude, lng: loc.Longitude,
			localDate: time.Now().AddDate(0, 0, days).UTC().Format("2006-01-02")}
	}
	stub := newTMStub(t, map[string][]tmShow{"K8vGEESE": {at("Black Cat", 20)}})
	outbound := guardOutbound(t)

	userID, _ := newPicksUser(t, pool, loc)
	if _, err := pool.Exec(ctx, `UPDATE users SET push_opt_in = true WHERE id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"K8vGEESE", "K8vQUIET"} {
		if ok, err := db.AddArtistPick(ctx, pool, userID, db.ArtistPick{AttractionID: id, Name: id}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	if n, ok, err := db.SetPickAlerts(ctx, pool, userID, true, maxSubscribedArtists); err != nil || !ok || n != 2 {
		t.Fatal(n, ok, err)
	}

	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	w := picksScanWorker(pool, stub.client(), nil)
	w.River = rc
	scan := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `DELETE FROM concert_cache`); err != nil {
			t.Fatal(err)
		}
		runScan(t, w, userID, loc)
	}
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const baselines = `SELECT count(*) FROM user_alert_baselines WHERE user_id = $1`
	const queued = `SELECT count(*) FROM river_job`

	// One permit for two picks: the scan is incomplete, so nothing is baselined.
	full := w.Ledger
	w.Ledger = &rate.Ledger{Pool: pool, Caps: rate.Caps{Ticketmaster: 1, TicketmasterAccount: 5000}}
	scan()
	if snap, hit, err := db.GetConcertSnapshot(ctx, pool, userID, jobs.LocationKey(loc)); err != nil || !hit || snap.Complete || snap.RetryAfter == nil {
		t.Fatalf("capped scan: hit=%v snapshot=%+v err=%v, want incomplete with a retry time", hit, snap, err)
	}
	if n := count(baselines, userID); n != 0 {
		t.Errorf("incomplete scan wrote %d baselines", n)
	}
	w.Ledger = full

	// First complete scan: both picks are baselined, at this place, nothing announced.
	scan()
	if n := count(baselines+` AND location_key = $2`, userID, jobs.LocationKey(loc)); n != 2 {
		t.Errorf("baselines = %d, want 2 (the pick with no shows is covered too)", n)
	}
	if n := count(queued); n != 0 {
		t.Fatalf("%d jobs queued before any new show", n)
	}

	// A new show, and only it, is announced once on each channel.
	stub.mu.Lock()
	stub.shows["K8vGEESE"] = append(stub.shows["K8vGEESE"], at("9:30 Club", 25))
	stub.mu.Unlock()
	scan()
	for _, kind := range []string{jobs.SendInstantNotifyArgs{}.Kind(), jobs.SendPushArgs{}.Kind()} {
		if n := count(queued+` WHERE kind = $1 AND args->>'user_id' = $2`, kind, userID.String()); n != 1 {
			t.Errorf("%s jobs = %d, want 1", kind, n)
		}
	}
	var venues string
	if err := pool.QueryRow(ctx, `
SELECT string_agg(DISTINCT c.data->>'venue', ',') FROM river_job j
CROSS JOIN jsonb_array_elements_text(j.args->'dedup_keys') k JOIN concerts c ON c.dedup_key = k`).Scan(&venues); err != nil {
		t.Fatal(err)
	}
	if venues != "9:30 Club" {
		t.Errorf("announced %q, want only the new show", venues)
	}

	// The show the alert treated as known is still new to the weekly digest.
	mail := &capturingSender{}
	dw := &jobs.SendDigestWorker{
		Pool: pool, Sender: mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" },
		Fallback:         jobs.FallbackLocation{Latitude: loc.Latitude, Longitude: loc.Longitude, RadiusMiles: loc.RadiusMiles},
	}
	if err := dw.Work(ctx, &river.Job[jobs.SendDigestArgs]{JobRow: &rivertype.JobRow{}, Args: jobs.SendDigestArgs{UserID: userID}}); err != nil {
		t.Fatal(err)
	}
	if msgs := mail.all(); len(msgs) != 1 || !strings.Contains(msgs[0].Text, "Black Cat") {
		t.Errorf("digest left out the show noted as known: %+v", msgs)
	}
	if len(outbound.seen) > 0 {
		t.Errorf("outbound requests: %v", outbound.seen)
	}
}
