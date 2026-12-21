package db_test

// These read and drop whole tables, so each gets a database of its own
// (testdb.Isolated): internal/db's shared testPool is one database for every
// package running in parallel, and the down-migration test removes a table.

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	. "github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

func testPool(t *testing.T) *pgxpool.Pool { return testdb.Isolated(t, "../../migrations") }

func insertUser(t *testing.T, pool *pgxpool.Pool, email string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var e any
	if email != "" {
		e = email
	}
	if _, err := pool.Exec(context.Background(), `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce, email)
VALUES ($1, $2, 'Test', ''::bytea, ''::bytea, $3)`, id, "spotify-"+id.String(), e); err != nil {
		t.Fatal(err)
	}
	return id
}

func pendingCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM invite_requests`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The janitor keeps a pending request for 90 days and a decided one for 30
// after its decision (CF-B38), and each step deletes only its own kind.
func TestPruneInviteRequestsByAgeAndKind(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	rows := []struct {
		addr, status        string
		createdDays, decDay int
	}{
		{"old-pending@example.com", "pending", 91, 0},
		{"young-pending@example.com", "pending", 89, 0},
		// An old request decided recently is kept: the clock is the decision.
		{"old-made-new-decided@example.com", "approved", 200, 29},
		{"old-decided@example.com", "approved", 200, 31},
		{"old-dismissed@example.com", "dismissed", 200, 31},
		{"young-dismissed@example.com", "dismissed", 40, 5},
	}
	for _, r := range rows {
		_, err := pool.Exec(ctx, `
INSERT INTO invite_requests (email, status, created_at, decided_at)
VALUES ($1, $2, now() - make_interval(days => $3),
        CASE WHEN $2 = 'pending' THEN NULL ELSE now() - make_interval(days => $4) END)`,
			r.addr, r.status, r.createdDays, r.decDay)
		if err != nil {
			t.Fatalf("insert %s: %v", r.addr, err)
		}
	}
	if n, err := PrunePendingInviteRequests(ctx, pool, InviteRequestPendingDays); err != nil || n != 1 {
		t.Fatalf("pending prune = %d, %v; want 1", n, err)
	}
	if n, err := PruneDecidedInviteRequests(ctx, pool, InviteRequestDecidedDays); err != nil || n != 2 {
		t.Fatalf("decided prune = %d, %v; want 2", n, err)
	}
	left := map[string]bool{}
	rs, err := pool.Query(ctx, `SELECT email FROM invite_requests`)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	for rs.Next() {
		var e string
		_ = rs.Scan(&e)
		left[e] = true
	}
	for _, want := range []string{"young-pending@example.com", "old-made-new-decided@example.com", "young-dismissed@example.com"} {
		if !left[want] {
			t.Errorf("%s was pruned too early", want)
		}
	}
	if len(left) != 3 {
		t.Errorf("left = %v, want exactly the three young rows", left)
	}
}

// Deleting an account deletes the requests made with its address, found by
// users.email or by its email identity, and nobody else's.
func TestDeleteUserRemovesOnlyItsOwnInviteRequests(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	// A Spotify account whose unverified users.email equals someone's request.
	byProfile := insertUser(t, pool, "Profile.Address@example.com")
	byIdentity := insertUser(t, pool, "")
	if _, err := pool.Exec(ctx, `INSERT INTO user_identities (provider, subject, user_id) VALUES ('email', 'identity.address@example.com', $1)`, byIdentity); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"profile.address@example.com", "identity.address@example.com", "bystander@example.com"} {
		if _, err := pool.Exec(ctx, `INSERT INTO invite_requests (email) VALUES ($1)`, a); err != nil {
			t.Fatal(err)
		}
	}
	// A decided request from the same address goes too.
	if _, err := pool.Exec(ctx, `INSERT INTO invite_requests (email, status, decided_at) VALUES ('profile.address@example.com', 'dismissed', now())`); err != nil {
		t.Fatal(err)
	}
	if err := DeleteUser(ctx, pool, byProfile, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n := pendingCount(t, pool); n != 4 {
		t.Fatalf("deleting an account matched on users.email: %d rows remain, want all 4", n)
	}
	if err := DeleteUser(ctx, pool, byIdentity, nil); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n := pendingCount(t, pool); n != 3 {
		t.Fatalf("after the identity deletion %d rows remain, want 3", n)
	}
	var gone int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM invite_requests WHERE email = 'identity.address@example.com'`).Scan(&gone); err != nil || gone != 0 {
		t.Fatalf("identity address rows = %d, %v; want 0", gone, err)
	}
}

func TestCreateInviteRequestDedupesAndStopsAtTheCap(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if ok, err := CreateInviteRequest(ctx, pool, "a@example.com"); err != nil || !ok {
		t.Fatalf("first = %v, %v", ok, err)
	}
	if ok, err := CreateInviteRequest(ctx, pool, "a@example.com"); err != nil || ok {
		t.Fatalf("repeat = %v, %v; want no write", ok, err)
	}
	// Once decided, the address may ask again.
	if _, err := pool.Exec(ctx, `UPDATE invite_requests SET status = 'dismissed', decided_at = now()`); err != nil {
		t.Fatal(err)
	}
	if ok, err := CreateInviteRequest(ctx, pool, "a@example.com"); err != nil || !ok {
		t.Fatalf("after a decision = %v, %v", ok, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO invite_requests (email) SELECT 'p' || g || '@example.com' FROM generate_series(1, $1) g`, MaxPendingInviteRequests-1); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateInviteRequest(ctx, pool, "late@example.com"); !errors.Is(err, ErrInviteRequestsFull) {
		t.Fatalf("at the cap err = %v, want ErrInviteRequestsFull", err)
	}
	// An address already pending is not "full", it is a repeat.
	if ok, err := CreateInviteRequest(ctx, pool, "a@example.com"); err != nil || ok {
		t.Fatalf("repeat at the cap = %v, %v", ok, err)
	}
}

// The down file removes the table and leaves the invite codes it pointed at.
func TestInviteRequestsDownMigrationRemovesTheTable(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	body, err := os.ReadFile("../../migrations/0031_invite_requests.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	exists := func() bool {
		var name *string
		if err := pool.QueryRow(ctx, `SELECT to_regclass('invite_requests')::text`).Scan(&name); err != nil {
			t.Fatal(err)
		}
		return name != nil
	}
	if !exists() {
		t.Fatal("the table should exist before the down file runs")
	}
	if _, err := pool.Exec(ctx, string(body)); err != nil {
		t.Fatalf("down: %v", err)
	}
	if exists() {
		t.Error("invite_requests survived the down migration")
	}
	var codes *string
	if err := pool.QueryRow(ctx, `SELECT to_regclass('invite_codes')::text`).Scan(&codes); err != nil || codes == nil {
		t.Error("the down file must not touch invite_codes")
	}
}
