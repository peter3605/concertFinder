package db

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CF-B42: the two tables behind "an alert never announces what the person
// could already see" (docs/decisions/0001-what-an-alert-already-knows.md).

func alertCount(t *testing.T, pool *pgxpool.Pool, table string, user uuid.UUID) int {
	t.Helper()
	return countForUser(t, pool, table, user)
}

func putSnapshot(t *testing.T, pool *pgxpool.Pool, user uuid.UUID, loc string, complete bool, refs string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
INSERT INTO user_concert_snapshots (user_id, location_key, computed_at, complete, artist_refs)
VALUES ($1, $2, now(), $3, $4::jsonb)`, user, loc, complete, refs); err != nil {
		t.Fatal(err)
	}
}

func TestSubscribingNotesWhatTheFeedAlreadyHolds(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertTestUser(t, pool, userOptIns{})
	putSnapshot(t, pool, user, "a", true, `{"k1":{"id":"tm:X","name":"X"},"k2":{"id":"tm:Y","name":"Y"}}`)
	putSnapshot(t, pool, user, "b", false, `{"k3":{"id":"tm:X","name":"X"}}`) // incomplete: ignored

	if ok, err := SubscribeArtist(ctx, pool, user, "tm:X", "X", 10); err != nil || !ok {
		t.Fatalf("subscribe: %v %v", ok, err)
	}
	if n := alertCount(t, pool, "user_alert_known", user); n != 2 { // k1 on both channels
		t.Errorf("known rows = %d, want 2", n)
	}
	if n := alertCount(t, pool, "user_alert_baselines", user); n != 1 {
		t.Errorf("baselines = %d, want 1 (the complete snapshot only)", n)
	}
	// A repeat call changes neither table.
	if _, err := SubscribeArtist(ctx, pool, user, "tm:X", "Renamed", 10); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM user_alert_known WHERE user_id = $1`, user); err != nil {
		t.Fatal(err)
	}
	if _, err := SubscribeArtist(ctx, pool, user, "tm:X", "Again", 10); err != nil {
		t.Fatal(err)
	}
	if n := alertCount(t, pool, "user_alert_known", user); n != 0 {
		t.Errorf("a repeat subscribe wrote %d known rows", n)
	}
}

func TestKnownShowIsStillNewToTheDigest(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertTestUser(t, pool, userOptIns{})
	if err := NoteAlertKnown(ctx, pool, user, ChannelEmail, []string{"show-1"}); err != nil {
		t.Fatal(err)
	}
	unsent, err := FilterUnsentDedupKeys(ctx, pool, user, ChannelEmail, []string{"show-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := unsent["show-1"]; !ok {
		t.Error("a show noted as known is missing from the digest's unsent set")
	}
	if got, _ := FilterUnknownDedupKeys(ctx, pool, user, ChannelEmail, []string{"show-1"}); len(got) != 0 {
		t.Errorf("known show passed the alert filter: %v", got)
	}
	if got, _ := FilterUnknownDedupKeys(ctx, pool, user, ChannelPush, []string{"show-1"}); len(got) != 1 {
		t.Errorf("known on email blocked push: %v", got)
	}
}

func TestSetPickAlertsIsAllOrNothingAtTheCap(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertTestUser(t, pool, userOptIns{})
	for _, id := range []string{"P1", "P2", "P3"} {
		if ok, err := AddArtistPick(ctx, pool, user, ArtistPick{AttractionID: id, Name: id}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	if _, err := SubscribeArtist(ctx, pool, user, "other", "Other", 10); err != nil {
		t.Fatal(err)
	}
	// 1 held + 3 new = 4 > 3.
	n, ok, err := SetPickAlerts(ctx, pool, user, true, 3)
	if err != nil || ok || n != 0 {
		t.Fatalf("over the cap: n=%d ok=%v err=%v", n, ok, err)
	}
	if got := alertCount(t, pool, "user_subscribed_artists", user); got != 1 {
		t.Errorf("subscriptions = %d after a refused bulk call, want 1", got)
	}
	n, ok, err = SetPickAlerts(ctx, pool, user, true, 10)
	if err != nil || !ok || n != 3 {
		t.Fatalf("on: n=%d ok=%v err=%v", n, ok, err)
	}
	n, ok, err = SetPickAlerts(ctx, pool, user, false, 10)
	if err != nil || !ok || n != 0 {
		t.Fatalf("off: n=%d ok=%v err=%v", n, ok, err)
	}
	if got := alertCount(t, pool, "user_subscribed_artists", user); got != 1 {
		t.Errorf("turning picks off touched the other subscription: %d left", got)
	}
}

func TestNewPickClearsBaselinePickingAgainDoesNot(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertTestUser(t, pool, userOptIns{})
	pick := ArtistPick{AttractionID: "K1", Name: "K"}
	if _, err := AddArtistPick(ctx, pool, user, pick); err != nil {
		t.Fatal(err)
	}
	if _, err := SubscribeArtist(ctx, pool, user, "tm:K1", "K", 10); err != nil {
		t.Fatal(err)
	}
	if err := WriteAlertBaselines(ctx, pool, user, "loc", []string{"tm:K1"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := AddArtistPick(ctx, pool, user, pick); err != nil { // again
		t.Fatal(err)
	}
	if n := alertCount(t, pool, "user_alert_baselines", user); n != 1 {
		t.Fatalf("picking again cleared the baseline (%d left)", n)
	}
	// Removed without ?alerts=off, then picked anew: the bell stays, the baseline goes.
	if err := RemoveArtistPick(ctx, pool, user, "K1"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddArtistPick(ctx, pool, user, pick); err != nil {
		t.Fatal(err)
	}
	if n := alertCount(t, pool, "user_alert_baselines", user); n != 0 {
		t.Errorf("a new pick left %d baselines", n)
	}
	if n := alertCount(t, pool, "user_subscribed_artists", user); n != 1 {
		t.Errorf("the bell went too: %d", n)
	}
}

func TestUnsubscribeAndAccountDeletionRemoveBothTables(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertTestUser(t, pool, userOptIns{})
	putSnapshot(t, pool, user, "a", true, `{"k1":{"id":"tm:X","name":"X"},"k2":{"id":"tm:Z","name":"Z"}}`)
	for _, id := range []string{"tm:X", "tm:Z"} {
		if _, err := SubscribeArtist(ctx, pool, user, id, id, 10); err != nil {
			t.Fatal(err)
		}
	}
	if err := UnsubscribeArtist(ctx, pool, user, "tm:X"); err != nil {
		t.Fatal(err)
	}
	if n := alertCount(t, pool, "user_alert_baselines", user); n != 1 {
		t.Errorf("baselines after unsubscribe = %d, want 1 (Z)", n)
	}
	if n := alertCount(t, pool, "user_alert_known", user); n != 2 { // Z's, both channels
		t.Errorf("known after unsubscribe = %d, want 2", n)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user); err != nil {
		t.Fatal(err)
	}
	for _, tbl := range []string{"user_alert_baselines", "user_alert_known"} {
		if n := alertCount(t, pool, tbl, user); n != 0 {
			t.Errorf("%s kept %d rows after the account went", tbl, n)
		}
	}
}

func TestJanitorKeepsAlertRowsWhileTheShowIsListed(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertTestUser(t, pool, userOptIns{})
	listed, gone := "janitor-listed-"+user.String(), "janitor-gone-"+user.String()
	if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date) VALUES ($1, '{}', $2)`, listed, time.Now().AddDate(0, 0, 300)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM concerts WHERE dedup_key = $1`, listed) })
	for _, k := range []string{listed, gone} {
		if err := NoteAlertKnown(ctx, pool, user, ChannelEmail, []string{k}); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO user_digest_sent (user_id, dedup_key, channel, sent_at) VALUES ($1, $2, 'email', now() - interval '200 days')`, user, k); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := PruneAlertKnown(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneOldDigestSent(ctx, pool, 180); err != nil {
		t.Fatal(err)
	}
	var known, sent []string
	for _, q := range []struct {
		sql string
		dst *[]string
	}{
		{`SELECT dedup_key FROM user_alert_known WHERE user_id = $1`, &known},
		{`SELECT dedup_key FROM user_digest_sent WHERE user_id = $1`, &sent},
	} {
		rows, err := pool.Query(ctx, q.sql, user)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var k string
			_ = rows.Scan(&k)
			*q.dst = append(*q.dst, k)
		}
		rows.Close()
	}
	if len(known) != 1 || known[0] != listed {
		t.Errorf("known rows left = %v, want only the listed show", known)
	}
	if len(sent) != 1 || sent[0] != listed {
		t.Errorf("sent rows left = %v, want only the listed show", sent)
	}
}
