package db_test

import (
	"context"
	"os"
	"testing"

	"github.com/peterho/concertfinder/internal/testdb"
)

// Migration 0032 deletes the retired source's quota counters and nothing
// else (CF-B40): Ticketmaster's rows, in both ledgers, survive it.
// Its own database: another package's setup empties rate_ledger (CF-B24, CF-B51).
func TestRemoveSongkickMigrationDeletesOnlySongkickCounters(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	user := alertMigrationUser(t, pool)

	const day = "2001-02-03"
	for _, q := range []string{
		`INSERT INTO rate_ledger (user_id, source, day, count) VALUES ('` + user.String() + `', 'songkick', '` + day + `', 7), ('` + user.String() + `', 'ticketmaster', '` + day + `', 9)`,
		`INSERT INTO rate_ledger_account (source, day, count) VALUES ('songkick', '` + day + `', 7), ('ticketmaster', '` + day + `', 9)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	body, err := os.ReadFile("../../migrations/0032_remove_songkick.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(body)); err != nil {
		t.Fatalf("up: %v", err)
	}
	down, err := os.ReadFile("../../migrations/0032_remove_songkick.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(down)); err != nil {
		t.Fatalf("down: %v", err)
	}

	count := func(q string, args ...any) int {
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM rate_ledger WHERE source = 'songkick'`); n != 0 {
		t.Errorf("rate_ledger still holds %d songkick rows", n)
	}
	if n := count(`SELECT count(*) FROM rate_ledger_account WHERE source = 'songkick'`); n != 0 {
		t.Errorf("rate_ledger_account still holds %d songkick rows", n)
	}
	if n := count(`SELECT count(*) FROM rate_ledger WHERE user_id = $1 AND source = 'ticketmaster' AND count = 9`, user); n != 1 {
		t.Errorf("the ticketmaster rate_ledger row was touched: %d", n)
	}
	if n := count(`SELECT count(*) FROM rate_ledger_account WHERE source = 'ticketmaster' AND day = $1 AND count = 9`, day); n != 1 {
		t.Errorf("the ticketmaster rate_ledger_account row was touched: %d", n)
	}
}
