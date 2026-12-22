package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
)

// What the site's privacy page says about "What your alerts have already
// covered" and "Notices we sent you" (CF-B48b). If one of these fails, the page
// is wrong too.
func TestAlertRecordsAreKeptAsThePrivacyPageSays(t *testing.T) {
	e := newAlertEnv(t, true, true)
	ctx := context.Background()
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := e.pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	known := func(key string) int {
		return count(`SELECT count(*) FROM user_alert_known WHERE user_id = $1 AND dedup_key = $2`, e.user.ID, key)
	}
	notices := func(key string) int {
		return count(`SELECT count(*) FROM user_show_notices WHERE user_id = $1 AND dedup_key = $2`, e.user.ID, key)
	}
	loc := concerts.Location{Latitude: 40.7128, Longitude: -74.006, RadiusMiles: 50}
	city, err := db.AddUserCity(ctx, e.pool, db.UserCity{
		UserID: e.user.ID, Latitude: loc.Latitude, Longitude: loc.Longitude, RadiusMiles: loc.RadiusMiles, Label: "New York",
	}, LocationKey(loc), 10)
	if err != nil {
		t.Fatal(err)
	}

	e.bell("A")
	left, current := show("A", future(1)), show("A", future(2))
	e.store(loc, []concerts.Concert{left}, true, time.Now())
	e.scan(loc, []concerts.Concert{left}, true, "tm:A")
	if e.baselines() != 1 || known(left.DedupKey) != 2 {
		t.Fatalf("setup: baselines %d, known %d; want 1 and 2", e.baselines(), known(left.DedupKey))
	}

	// "A place stays noted while the alert is on, even if you remove that place."
	ok, err := db.DeleteUserCity(ctx, e.pool, e.user.ID, city.ID, func(c db.UserCity) string {
		return LocationKey(concerts.Location{Latitude: c.Latitude, Longitude: c.Longitude, RadiusMiles: c.RadiusMiles})
	})
	if err != nil || !ok {
		t.Fatalf("delete city: %v %v", ok, err)
	}
	if n := e.baselines(); n != 1 {
		t.Errorf("places noted after removing the city = %d, want 1", n)
	}

	// "Turning the alert off removes the places and the notes for shows in your
	// current results." The removed city's show is in none, so it is left over.
	e.store(alertLoc, []concerts.Concert{current}, true, time.Now())
	e.scan(alertLoc, []concerts.Concert{current}, true, "tm:A")
	if known(current.DedupKey) != 2 {
		t.Fatalf("setup: current show noted %d times, want 2", known(current.DedupKey))
	}
	if err := db.UnsubscribeArtist(ctx, e.pool, e.user.ID, "tm:A"); err != nil {
		t.Fatal(err)
	}
	if n := e.baselines(); n != 0 {
		t.Errorf("places noted after the alert went = %d, want 0", n)
	}
	if n := known(current.DedupKey); n != 0 {
		t.Errorf("notes for a show in the current results = %d, want 0", n)
	}
	if n := known(left.DedupKey); n != 2 {
		t.Errorf("notes for a show in no results = %d, want 2 until the show goes", n)
	}

	// "... removed about a week after the show", notes and notices alike.
	if err := db.RecordShowNotices(ctx, e.pool, e.user.ID, db.ChannelEmail,
		[]db.NoticeKey{{DedupKey: left.DedupKey, Kind: db.NoticeOnSale}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		daysAgo, known, notices int
	}{{6, 2, 1}, {8, 0, 0}} {
		if _, err := e.pool.Exec(ctx, `UPDATE concerts SET event_date = now() - make_interval(days => $2) WHERE dedup_key = $1`,
			left.DedupKey, c.daysAgo); err != nil {
			t.Fatal(err)
		}
		if err := (&JanitorWorker{Pool: e.pool}).Work(ctx, &river.Job[JanitorArgs]{}); err != nil {
			t.Fatal(err)
		}
		if k, n := known(left.DedupKey), notices(left.DedupKey); k != c.known || n != c.notices {
			t.Errorf("%d days after the show: known %d, notices %d; want %d and %d", c.daysAgo, k, n, c.known, c.notices)
		}
	}
}

// "Notes about new shows are kept for at least 180 days after we send them, and
// until the show is removed from our listings ... Deleting your account removes
// them all", and "The unsubscribe link in any email turns off all of these
// emails" (CF-B48b, fix round 1).
func TestSentNotesAndUnsubscribeWorkAsThePrivacyPageSays(t *testing.T) {
	e := newAlertEnv(t, true, true)
	ctx := context.Background()
	listed := show("A", future(1))
	e.store(alertLoc, []concerts.Concert{listed}, true, time.Now())
	for _, r := range []struct {
		key     string
		daysAgo int
	}{{"gone-170", 170}, {"gone-190", 190}, {listed.DedupKey, 190}} {
		if err := db.RecordDigestSent(ctx, e.pool, e.user.ID, db.ChannelEmail, []string{r.key}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `UPDATE user_digest_sent SET sent_at = now() - make_interval(days => $3) WHERE user_id = $1 AND dedup_key = $2`,
			e.user.ID, r.key, r.daysAgo); err != nil {
			t.Fatal(err)
		}
	}
	if err := (&JanitorWorker{Pool: e.pool}).Work(ctx, &river.Job[JanitorArgs]{}); err != nil {
		t.Fatal(err)
	}
	sent := func(key string) (n int) {
		t.Helper()
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM user_digest_sent WHERE user_id = $1 AND dedup_key = $2`, e.user.ID, key).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for key, want := range map[string]int{"gone-170": 1, "gone-190": 0, listed.DedupKey: 1} {
		if n := sent(key); n != want {
			t.Errorf("sent notes for %s after the janitor = %d, want %d", key, n, want)
		}
	}

	if _, err := e.pool.Exec(ctx, `UPDATE users SET digest_opt_in = true WHERE id = $1`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.OptOutAllEmail(ctx, e.pool, e.user.ID); err != nil {
		t.Fatal(err)
	}
	u, err := db.GetUserByID(ctx, e.pool, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if u.DigestOptIn || u.InstantNotifyOptIn || !u.PushOptIn {
		t.Errorf("after unsubscribing: digest %v, alerts %v, push %v; want both emails off and push untouched",
			u.DigestOptIn, u.InstantNotifyOptIn, u.PushOptIn)
	}

	if err := db.DeleteUser(ctx, e.pool, e.user.ID, nil); err != nil {
		t.Fatal(err)
	}
	if n := sent("gone-170") + sent(listed.DedupKey); n != 0 {
		t.Errorf("sent notes after deleting the account = %d, want 0", n)
	}
}
