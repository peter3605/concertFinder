package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Invite requests (CF-B38, docs/specs/invite-requests.md, migration 0031): a
// stranger asks for an invite and the operator answers by hand. Nothing in
// this file admits anyone; an approval mints an ordinary invite code.

const (
	// MaxPendingInviteRequests bounds the table. An IP limiter alone does not
	// bound a table, so a request that would be the 501st pending is dropped.
	MaxPendingInviteRequests = 500
	// InviteRequestCodeDays is how long a code minted for a request lives.
	InviteRequestCodeDays = 30
	// InviteRequestLease is how long an approval's claim on its row blocks
	// another approval or a dismissal. Longer than the 45 s send timeout.
	InviteRequestLease = 2 * time.Minute
	// InviteRequestCodeNote is the note on a minted code. It holds no
	// address: codes are kept forever and requests are not.
	InviteRequestCodeNote = "invite request"

	// Retention, in days: a pending request after it was made, a decided one
	// after it was decided.
	InviteRequestPendingDays = 90
	InviteRequestDecidedDays = 30
)

// ErrInviteRequestsFull means the pending table is at MaxPendingInviteRequests.
var ErrInviteRequestsFull = errors.New("invite requests: too many pending")

// CreateInviteRequest records a pending request for email (already
// normalized) and reports whether it wrote a row. An address that already
// has a pending row writes nothing, so its created_at does not move and
// asking again does not lose a place.
func CreateInviteRequest(ctx context.Context, pool *pgxpool.Pool, email string) (bool, error) {
	const q = `
INSERT INTO invite_requests (email)
SELECT $1 WHERE (SELECT count(*) FROM invite_requests WHERE status = 'pending') < $2
ON CONFLICT (email) WHERE status = 'pending' DO NOTHING`
	tag, err := pool.Exec(ctx, q, email, MaxPendingInviteRequests)
	if err != nil {
		return false, fmt.Errorf("create invite request: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	var exists bool
	var pending int
	if err := pool.QueryRow(ctx, `
SELECT EXISTS (SELECT 1 FROM invite_requests WHERE email = $1 AND status = 'pending'),
       (SELECT count(*) FROM invite_requests WHERE status = 'pending')`, email).Scan(&exists, &pending); err != nil {
		return false, fmt.Errorf("create invite request: %w", err)
	}
	if !exists && pending >= MaxPendingInviteRequests {
		return false, ErrInviteRequestsFull
	}
	return false, nil
}

// InviteRequest is one pending request as the console lists it.
type InviteRequest struct {
	ID        uuid.UUID
	Email     string
	CreatedAt time.Time
	// CodeMinted is true when an earlier approval minted a code but did not
	// finish, so the page can say "not sent yet".
	CodeMinted bool
}

// ListPendingInviteRequests returns pending requests, oldest first.
func ListPendingInviteRequests(ctx context.Context, pool *pgxpool.Pool) ([]InviteRequest, error) {
	rows, err := pool.Query(ctx, `
SELECT id, email, created_at, invite_code IS NOT NULL
FROM invite_requests WHERE status = 'pending' ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list invite requests: %w", err)
	}
	defer rows.Close()
	var out []InviteRequest
	for rows.Next() {
		var r InviteRequest
		if err := rows.Scan(&r.ID, &r.Email, &r.CreatedAt, &r.CodeMinted); err != nil {
			return nil, fmt.Errorf("scan invite request: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ApproveState is the outcome of BeginInviteApproval.
type ApproveState int

const (
	ApproveNotFound ApproveState = iota
	// ApproveDone: already approved, or the earlier mail provably arrived
	// (its code was redeemed). Nothing is minted or sent.
	ApproveDone
	ApproveDismissed
	ApproveInProgress
	// ApproveSend: the caller holds the lease and must send Code to Email.
	ApproveSend
)

// ApprovalClaim is what BeginInviteApproval hands back.
type ApprovalClaim struct {
	State ApproveState
	Email string
	Code  string
	// Lease identifies this claim, so a failed send clears its own lease and
	// not one a later approval took after this one went stale.
	Lease time.Time
}

// BeginInviteApproval is steps 1 and 2 of an approval: under a row lock it
// decides what is to be done, mints (or reuses) the code and takes the lease.
// The send happens outside, after this commits.
func BeginInviteApproval(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID) (ApprovalClaim, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return ApprovalClaim{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		status, email string
		code          *string
		leased        bool
	)
	err = tx.QueryRow(ctx, `
SELECT status, email, invite_code,
       send_claimed_at IS NOT NULL AND send_claimed_at > now() - make_interval(secs => $2)
FROM invite_requests WHERE id = $1 FOR UPDATE`, id, InviteRequestLease.Seconds()).
		Scan(&status, &email, &code, &leased)
	if errors.Is(err, pgx.ErrNoRows) {
		return ApprovalClaim{State: ApproveNotFound}, nil
	}
	if err != nil {
		return ApprovalClaim{}, fmt.Errorf("lock invite request: %w", err)
	}
	switch {
	case status == "approved":
		return ApprovalClaim{State: ApproveDone}, nil
	case status == "dismissed":
		return ApprovalClaim{State: ApproveDismissed}, nil
	case leased:
		return ApprovalClaim{State: ApproveInProgress}, nil
	}

	var use string
	if code != nil {
		c, err := scanInvite(tx.QueryRow(ctx, `SELECT `+inviteColumns+` FROM invite_codes WHERE code = $1`, *code))
		if err != nil {
			return ApprovalClaim{}, err
		}
		if c.Redemptions > 0 {
			// The earlier mail arrived and was used. Say so and send nothing.
			if _, err := tx.Exec(ctx, `
UPDATE invite_requests SET status = 'approved', decided_at = now(), send_claimed_at = NULL
WHERE id = $1`, id); err != nil {
				return ApprovalClaim{}, fmt.Errorf("mark invite request approved: %w", err)
			}
			if err := tx.Commit(ctx); err != nil {
				return ApprovalClaim{}, err
			}
			return ApprovalClaim{State: ApproveDone}, nil
		}
		if c.Usable(time.Now()) {
			use = c.Code
			// The mail says the code lasts 30 days, so a late retry moves the
			// expiry rather than mailing a code with a day left.
			exp := time.Now().UTC().AddDate(0, 0, InviteRequestCodeDays)
			if _, err := tx.Exec(ctx, `UPDATE invite_codes SET expires_at = $2 WHERE code = $1`, use, exp); err != nil {
				return ApprovalClaim{}, fmt.Errorf("extend request code: %w", err)
			}
		}
	}
	if use == "" {
		minted, err := NewInviteCode()
		if err != nil {
			return ApprovalClaim{}, err
		}
		exp := time.Now().UTC().AddDate(0, 0, InviteRequestCodeDays)
		c, err := CreateInviteCodeTx(ctx, tx, minted, InviteRequestCodeNote, 1, &exp, false)
		if err != nil {
			return ApprovalClaim{}, err
		}
		use = c.Code
		if _, err := tx.Exec(ctx, `UPDATE invite_requests SET invite_code = $2 WHERE id = $1`, id, use); err != nil {
			return ApprovalClaim{}, fmt.Errorf("store invite code on request: %w", err)
		}
	}
	var lease time.Time
	if err := tx.QueryRow(ctx, `
UPDATE invite_requests SET send_claimed_at = now() WHERE id = $1 RETURNING send_claimed_at`, id).Scan(&lease); err != nil {
		return ApprovalClaim{}, fmt.Errorf("take invite request lease: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ApprovalClaim{}, err
	}
	return ApprovalClaim{State: ApproveSend, Email: email, Code: use, Lease: lease}, nil
}

// FinishInviteApproval is step 4. A sent mail marks the request approved; a
// failed one only releases this claim's lease, leaving the request pending
// with its code, so approving again retries with the same code.
func FinishInviteApproval(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID, lease time.Time, sent bool) error {
	var err error
	if sent {
		_, err = pool.Exec(ctx, `
UPDATE invite_requests SET status = 'approved', decided_at = now(), send_claimed_at = NULL
WHERE id = $1 AND status = 'pending'`, id)
	} else {
		_, err = pool.Exec(ctx, `
UPDATE invite_requests SET send_claimed_at = NULL WHERE id = $1 AND send_claimed_at = $2`, id, lease)
	}
	if err != nil {
		return fmt.Errorf("finish invite approval: %w", err)
	}
	return nil
}

// DismissState is the outcome of DismissInviteRequest.
type DismissState int

const (
	DismissNotFound DismissState = iota
	// DismissDone covers both a fresh dismissal and an already dismissed row.
	DismissDone
	DismissApproved
	DismissInProgress
)

// DismissInviteRequest marks a request dismissed and disables an unredeemed
// code that an unfinished approval left on it. It sends nothing.
func DismissInviteRequest(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID) (DismissState, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return DismissNotFound, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		status string
		code   *string
		leased bool
	)
	err = tx.QueryRow(ctx, `
SELECT status, invite_code,
       send_claimed_at IS NOT NULL AND send_claimed_at > now() - make_interval(secs => $2)
FROM invite_requests WHERE id = $1 FOR UPDATE`, id, InviteRequestLease.Seconds()).Scan(&status, &code, &leased)
	if errors.Is(err, pgx.ErrNoRows) {
		return DismissNotFound, nil
	}
	if err != nil {
		return DismissNotFound, fmt.Errorf("lock invite request: %w", err)
	}
	switch {
	case status == "dismissed":
		return DismissDone, nil
	case status == "approved":
		return DismissApproved, nil
	case leased:
		return DismissInProgress, nil
	}
	if _, err := tx.Exec(ctx, `
UPDATE invite_requests SET status = 'dismissed', decided_at = now(), send_claimed_at = NULL
WHERE id = $1`, id); err != nil {
		return DismissNotFound, fmt.Errorf("dismiss invite request: %w", err)
	}
	if code != nil {
		if _, err := tx.Exec(ctx, `
UPDATE invite_codes SET disabled_at = COALESCE(disabled_at, now())
WHERE code = $1 AND redemptions = 0`, *code); err != nil {
			return DismissNotFound, fmt.Errorf("disable request code: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return DismissNotFound, err
	}
	return DismissDone, nil
}

// PrunePendingInviteRequests deletes requests nobody answered, days after
// they were made.
func PrunePendingInviteRequests(ctx context.Context, pool *pgxpool.Pool, days int) (int64, error) {
	tag, err := pool.Exec(ctx, `
DELETE FROM invite_requests WHERE status = 'pending' AND created_at < now() - make_interval(days => $1)`, days)
	return tag.RowsAffected(), err
}

// PruneDecidedInviteRequests deletes approved and dismissed requests, days
// after the decision.
func PruneDecidedInviteRequests(ctx context.Context, pool *pgxpool.Pool, days int) (int64, error) {
	tag, err := pool.Exec(ctx, `
DELETE FROM invite_requests WHERE status <> 'pending' AND decided_at < now() - make_interval(days => $1)`, days)
	return tag.RowsAffected(), err
}

// deleteInviteRequestsForUserTx removes the requests made with the email
// identity of an account being deleted. users.email is deliberately not
// matched: a Spotify account's address is unverified, so it could belong to
// someone else's request. Other people's requests are untouched.
func deleteInviteRequestsForUserTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `
DELETE FROM invite_requests WHERE email IN (
  SELECT subject FROM user_identities WHERE user_id = $1 AND provider = 'email')`, userID)
	if err != nil {
		return fmt.Errorf("delete invite requests: %w", err)
	}
	return nil
}
