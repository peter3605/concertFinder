package jobs

import (
	"context"
	"testing"

	"github.com/riverqueue/river"

	"github.com/peterho/concertfinder/internal/testdb"
)

// The prune functions are tested in internal/db; this proves the janitor runs
// both, each with its own number of days.
func TestJanitorPrunesInviteRequests(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
INSERT INTO invite_requests (email, status, created_at, decided_at) VALUES
 ('pending-91@example.com',   'pending',   now() - interval '91 days',  NULL),
 ('pending-89@example.com',   'pending',   now() - interval '89 days',  NULL),
 ('approved-31@example.com',  'approved',  now() - interval '40 days',  now() - interval '31 days'),
 ('dismissed-31@example.com', 'dismissed', now() - interval '40 days',  now() - interval '31 days'),
 ('approved-29@example.com',  'approved',  now() - interval '110 days', now() - interval '29 days')`); err != nil {
		t.Fatal(err)
	}
	if err := (&JanitorWorker{Pool: pool}).Work(ctx, &river.Job[JanitorArgs]{}); err != nil {
		t.Fatalf("janitor: %v", err)
	}
	var left string
	if err := pool.QueryRow(ctx, `SELECT string_agg(email, ',' ORDER BY email) FROM invite_requests`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if want := "approved-29@example.com,pending-89@example.com"; left != want {
		t.Errorf("left = %q, want %q", left, want)
	}
}
