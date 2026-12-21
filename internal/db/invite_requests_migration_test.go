package db_test

import (
	"context"
	"os"
	"testing"

	. "github.com/peterho/concertfinder/internal/db"
)

// Down and then up again, with a code and a request that references it already
// there: the code survives and the new table works (CFI-10).
func TestInviteRequestsMigrationDownThenUp(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if _, err := CreateInviteCode(ctx, pool, "CF-TEST-CODE", "kept", 1, nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO invite_requests (email, invite_code) VALUES ('a@example.com', 'CF-TEST-CODE')`); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"down", "up"} {
		body, err := os.ReadFile("../../migrations/0031_invite_requests." + f + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	var codes int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM invite_codes WHERE code = 'CF-TEST-CODE'`).Scan(&codes); err != nil || codes != 1 {
		t.Errorf("codes = %d, %v; the code must survive", codes, err)
	}
	if ok, err := CreateInviteRequest(ctx, pool, "a@example.com"); err != nil || !ok {
		t.Errorf("request after down and up = %v, %v", ok, err)
	}
}
