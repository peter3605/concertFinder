package db_test

import (
	"context"
	"os"
	"testing"
	"time"

	. "github.com/peterho/concertfinder/internal/db"
)

// Migration 0033 (CF-B43): up, down and up again on a database of its own, with
// rows written the way the release before it wrote them.
func TestShowStatusMigrationDownThenUp(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertUser(t, pool, "notice@example.com")

	// Rows without any of the new columns, as the previous release writes them.
	if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date) VALUES ('old-row', '{}', now())`); err != nil {
		t.Fatalf("a concerts row written without the new columns: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_saved_concerts (user_id, dedup_key) VALUES ($1, 'old-row')`, user); err != nil {
		t.Fatalf("a save written without moved_from: %v", err)
	}
	var ids []string
	var status, superseded, movedFrom *string
	if err := pool.QueryRow(ctx, `SELECT tm_event_ids, status, superseded_by FROM concerts WHERE dedup_key = 'old-row'`).Scan(&ids, &status, &superseded); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 0 || status != nil || superseded != nil {
		t.Errorf("defaults = %v %v %v, want an empty list and NULLs", ids, status, superseded)
	}
	if err := pool.QueryRow(ctx, `SELECT moved_from FROM user_saved_concerts WHERE dedup_key = 'old-row'`).Scan(&movedFrom); err != nil || movedFrom != nil {
		t.Errorf("moved_from = %v, %v", movedFrom, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_show_notices (user_id, dedup_key, kind, channel) VALUES ($1, 'old-row', 'canceled', 'sms')`, user); err == nil {
		t.Error("the notice ledger accepted a channel other than email or push")
	}

	for _, f := range []string{"down", "up"} {
		body, err := os.ReadFile("../../migrations/0033_show_status." + f + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if f == "down" {
			var n int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'concerts' AND column_name IN ('status','as_of','tm_event_ids','superseded_by','status_changed_at')`).Scan(&n); err != nil || n != 0 {
				t.Errorf("down left %d columns (%v)", n, err)
			}
			// The release before still works against the rolled-back schema.
			if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date) VALUES ('mid-row', '{}', now())
				ON CONFLICT (dedup_key) DO UPDATE SET data = EXCLUDED.data`); err != nil {
				t.Errorf("a plain upsert after down: %v", err)
			}
		}
	}
	// The rows written before survive the round trip, and the new table works.
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM concerts WHERE dedup_key IN ('old-row','mid-row')`).Scan(&n); err != nil || n != 2 {
		t.Errorf("concerts rows after down and up = %d, %v", n, err)
	}
	if err := RecordShowNotices(ctx, pool, user, ChannelEmail, []NoticeKey{{DedupKey: "old-row", Kind: NoticeCanceled}}); err != nil {
		t.Errorf("ledger after down and up: %v", err)
	}
}

// The janitor step drops a notice once its show has left concerts, and keeps
// the rest; a user's deletion takes their notices with it.
func TestPruneShowNoticesKeepsNoticesWhoseShowRemains(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	user := insertUser(t, pool, "prune@example.com")
	if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date) VALUES ('kept', '{}', now())`); err != nil {
		t.Fatal(err)
	}
	if err := RecordShowNotices(ctx, pool, user, ChannelPush, []NoticeKey{
		{DedupKey: "kept", Kind: NoticeCanceled}, {DedupKey: "gone", Kind: NoticeCanceled}, {DedupKey: "gone", Kind: NoticePostponed},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := PruneShowNotices(ctx, pool)
	if err != nil || n != 2 {
		t.Fatalf("PruneShowNotices = %d, %v; want the two rows of the show that is gone", n, err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_show_notices WHERE dedup_key = 'kept'`).Scan(&left); err != nil || left != 1 {
		t.Errorf("rows for the show that remains = %d, %v", left, err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_show_notices`).Scan(&left); err != nil || left != 0 {
		t.Errorf("deleting the user left %d notice rows, %v", left, err)
	}
}

// Who is owed what is one query for the sweep and the send. The rules it holds
// are tested end to end in internal/jobs; here, the clock is an argument.
func TestListOwedShowNoticesTakesTheClockAsAnArgument(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce, email, instant_notify_opt_in)
		VALUES ('00000000-0000-0000-0000-0000000000aa', 'sp-clock', 'T', '\x00', '\x00', 'c@example.com', true)`); err != nil {
		t.Fatal(err)
	}
	changed := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `INSERT INTO concerts (dedup_key, data, event_date, status, status_changed_at, as_of) VALUES ('c1', '{}', '2027-06-01', 'canceled', $1, $1)`, changed); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_saved_concerts (user_id, dedup_key, saved_at) VALUES ('00000000-0000-0000-0000-0000000000aa', 'c1', $1)`, changed.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		now  time.Time
		want int
	}{
		"inside the window":     {changed.Add(47 * time.Hour), 1},
		"past the window":       {changed.Add(49 * time.Hour), 0},
		"after the show starts": {time.Date(2027, 6, 2, 0, 0, 0, 0, time.UTC), 0},
	} {
		got, err := ListOwedShowNotices(ctx, pool, tc.now, [16]byte{}, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != tc.want {
			t.Errorf("%s: %d owed, want %d", name, len(got), tc.want)
		}
	}
}
