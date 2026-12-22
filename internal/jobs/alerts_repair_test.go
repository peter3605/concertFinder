package jobs

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
)

// A bell repaired by migration 0037 (CF-B42d) has no baseline, so the first
// complete scan notes what is listed and only a later show is announced.
func TestAlertRepairedBellAnnouncesOnlyWhatAppearsLater(t *testing.T) {
	e := newAlertEnv(t, true, true)
	ctx := context.Background()
	old := show("A", future(1))
	e.pick("A", time.Hour)
	e.store(alertLoc, []concerts.Concert{old}, true, time.Now())
	if _, err := e.pool.Exec(ctx, `
INSERT INTO user_subscribed_artists (user_id, spotify_artist_id, display_name)
VALUES ($1, 'tm%3AA', 'Artist A')`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile("../../migrations/0037_repair_encoded_pick_alerts.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, string(up)); err != nil {
		t.Fatal(err)
	}
	if e.baselines() != 0 {
		t.Fatalf("baselines = %d, want none for a repaired bell", e.baselines())
	}

	f := e.scan(alertLoc, []concerts.Concert{old}, true, "tm:A")
	wantJobs(t, "first email", f.email)
	wantJobs(t, "first push", f.push)
	if e.baselines() != 1 {
		t.Fatalf("baselines = %d after a complete scan, want 1", e.baselines())
	}

	fresh := show("A", future(2))
	f = e.scan(alertLoc, []concerts.Concert{old, fresh}, true, "tm:A")
	wantJobs(t, "email", f.email, fresh.DedupKey)
	wantJobs(t, "push", f.push, fresh.DedupKey)
}
