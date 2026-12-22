package db_test

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// Migration 0036 on a database that already has subscriptions, down and up
// twice. It drops tables, so it runs in a database of its own: DDL in the
// shared one can deadlock a parallel package (CF-B24, testdb.Empty).
func TestAlertMigrationBaselinesExistingSubscriptionsAndDownWorks(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	user, other := alertMigrationUser(t, pool), alertMigrationUser(t, pool)
	for _, loc := range []string{"a", "b"} {
		if err := db.UpsertConcertSnapshot(ctx, pool, db.ConcertSnapshot{UserID: user, LocationKey: loc, DedupKeys: []string{}, Complete: true}); err != nil {
			t.Fatal(err)
		}
	}
	// other has a bell and no snapshot, so there is no place to baseline.
	if _, err := pool.Exec(ctx, `INSERT INTO user_subscribed_artists (user_id, spotify_artist_id) VALUES ($1, 'sp1'), ($1, 'sp2'), ($2, 'sp1')`, user, other); err != nil {
		t.Fatal(err)
	}
	count := func(u uuid.UUID) (n int) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_alert_baselines WHERE user_id = $1`, u).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for range 2 {
		for _, f := range []string{"down", "up"} {
			body, err := os.ReadFile("../../migrations/0036_alert_known." + f + ".sql")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, string(body)); err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			if f == "down" {
				var left int
				if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name IN ('user_alert_known', 'user_alert_baselines')`).Scan(&left); err != nil {
					t.Fatal(err)
				}
				if left != 0 {
					t.Errorf("down left %d of the two tables", left)
				}
			}
		}
		if n := count(user); n != 4 { // 2 artists x 2 places
			t.Errorf("baselines = %d, want 4", n)
		}
		if n := count(other); n != 0 {
			t.Errorf("another user got %d baselines", n)
		}
	}
}

func alertMigrationUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce)
VALUES ($1, $2, 'Test', ''::bytea, ''::bytea)`, id, "alert-"+id.String()); err != nil {
		t.Fatal(err)
	}
	return id
}

// ?alerts=off removes the pick and its bell together or neither: a failure on
// the second half must put the pick back.
func TestRemovePickAndAlertIsAllOrNothing(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	user := alertMigrationUser(t, pool)
	if ok, err := db.AddArtistPick(ctx, pool, user, db.ArtistPick{AttractionID: "P", Name: "P"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := db.SubscribeArtist(ctx, pool, user, "tm:P", "P", 10); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := pool.Exec(ctx, `
CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused by test'; END $$;
CREATE TRIGGER refuse BEFORE DELETE ON user_subscribed_artists FOR EACH ROW EXECUTE FUNCTION refuse();`); err != nil {
		t.Fatal(err)
	}
	if err := db.RemoveArtistPickAndAlert(ctx, pool, user, "P"); err == nil {
		t.Fatal("the failure was not reported")
	}
	if has, err := db.HasArtistPicks(ctx, pool, user); err != nil || !has {
		t.Errorf("pick gone though its alert could not be removed (has=%v err=%v)", has, err)
	}
	if _, err := pool.Exec(ctx, `DROP TRIGGER refuse ON user_subscribed_artists`); err != nil {
		t.Fatal(err)
	}
	if err := db.RemoveArtistPickAndAlert(ctx, pool, user, "P"); err != nil {
		t.Fatal(err)
	}
	picked, _ := db.HasArtistPicks(ctx, pool, user)
	bell, _ := db.PickHasAlert(ctx, pool, user, "P")
	if picked || bell {
		t.Errorf("after removal: picked=%v bell=%v", picked, bell)
	}
}
