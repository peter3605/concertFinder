package db

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Storage for canceled, postponed and rescheduled shows (CF-B43,
// docs/specs/show-status.md): finding the row a moved show replaced, moving
// people's saves onto the row that replaced it, and the ledger of notices sent
// about a saved show.

// MoveCandidate is a stored show that another listing might be the new date of.
type MoveCandidate struct {
	DedupKey   string
	Data       []byte
	AsOf       *time.Time
	TMEventIDs []string
}

// MoveCandidates returns the stored, not yet replaced rows
// that share at least one Ticketmaster event ID with ids. Whether one of them
// really is the same show on another day (same artist, every ID covered, an
// older answer) is decided in concerts.ApplyMoves, which is where the artist
// normalizer lives; this is only the indexed lookup.
func MoveCandidates(ctx context.Context, pool *pgxpool.Pool, ids []string) ([]MoveCandidate, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	const q = `
SELECT dedup_key, data, as_of, tm_event_ids
FROM concerts
WHERE tm_event_ids && $1::text[] AND superseded_by IS NULL
`
	rows, err := pool.Query(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MoveCandidate
	for rows.Next() {
		var c MoveCandidate
		if err := rows.Scan(&c.DedupKey, &c.Data, &c.AsOf, &c.TMEventIDs); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// MoveSaves records that oldKey became newKey and moves every save of the old
// row onto the new one, in one transaction. oldDay is the venue day of the old
// row, "2006-01-02", which becomes each save's moved_from unless it already
// has one.
//
// A save keeps its saved_at and artist_ref: it is the same save of the same
// show. A person who had the new row saved already keeps that save, which
// gains moved_from, and the old one goes; nobody ends up with two cards for one
// night. newAsOf is when Ticketmaster answered with the new row; the old row is
// replaced only if its own answer is older, checked in the statement that
// replaces it, because a newer one may have been stored since the caller
// looked. Only rows of the old key are touched, so no other show's saves move
// (CFI-5), and each person's own moved_from is their own.
func MoveSaves(ctx context.Context, pool *pgxpool.Pool, oldKey, newKey, oldDay string, newAsOf time.Time) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// The target may have been replaced itself since the caller looked: the
	// saves go to the live row, and a target that resolves back to the old key
	// is no move at all.
	newKey, err = ResolveSuperseded(ctx, tx, newKey)
	if err != nil {
		return err
	}
	if newKey == oldKey {
		return nil
	}
	tag, err := tx.Exec(ctx, `
UPDATE concerts SET superseded_by = $2
WHERE dedup_key = $1 AND superseded_by IS NULL AND (as_of IS NULL OR as_of < $3)
`, oldKey, newKey, newAsOf)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil // someone else moved it first, or a newer answer about it arrived
	}
	// A move is not news: when the new row says what the old one did, it has
	// been that way since the old one was, and a save made after that, or a
	// change older than 48 hours, must not become a notice because the row is
	// new (CFI-7). A change the old row's savers are still owed stays owed.
	if _, err := tx.Exec(ctx, `
UPDATE concerts x SET status_changed_at = y.status_changed_at
FROM concerts y
WHERE x.dedup_key = $2 AND y.dedup_key = $1
  AND x.status IS NOT NULL AND x.status = y.status
  AND (y.status_changed_at IS NULL OR y.status_changed_at < x.status_changed_at)
`, oldKey, newKey); err != nil {
		return err
	}
	// A notice about the old day was a notice about this show: it carries over
	// only for the kind the new row is in now, so a show still postponed on its
	// new day is not announced twice and a later change still is.
	if _, err := tx.Exec(ctx, `
INSERT INTO user_show_notices (user_id, dedup_key, kind, channel, sent_at)
SELECT n.user_id, $2, n.kind, n.channel, n.sent_at
FROM user_show_notices n
JOIN concerts c ON c.dedup_key = $2
WHERE n.dedup_key = $1 AND n.kind = c.status
  AND EXISTS (SELECT 1 FROM user_saved_concerts s WHERE s.user_id = n.user_id AND s.dedup_key = $1)
ON CONFLICT DO NOTHING
`, oldKey, newKey); err != nil {
		return err
	}
	// An on-sale reminder is once per show, so it follows the show for
	// everyone, saver or alert holder (CF-B44b), with every reminder of the
	// same night: another act's row may be the one that was reminded. A row
	// that already left the night counts only if it shares an event ID, as in
	// ListOwedOnSaleReminders. Spelled arrayoverlap because a test counts
	// MoveCandidates' lookups by their SQL operator.
	if _, err := tx.Exec(ctx, `
INSERT INTO user_show_notices (user_id, dedup_key, kind, channel, sent_at)
SELECT n.user_id, $2, n.kind, n.channel, n.sent_at
FROM user_show_notices n
JOIN concerts a ON a.dedup_key = $1
LEFT JOIN concerts o ON o.dedup_key = n.dedup_key
WHERE n.kind = 'on_sale'
  AND (n.dedup_key = $1
    OR (o.event_key = a.event_key
      AND (o.superseded_by IS NULL OR arrayoverlap(o.tm_event_ids, a.tm_event_ids))))
ON CONFLICT DO NOTHING
`, oldKey, newKey); err != nil {
		return err
	}
	// Already saved on the new date: that save stays and says where it came from.
	if _, err := tx.Exec(ctx, `
UPDATE user_saved_concerts nw
SET moved_from = COALESCE(nw.moved_from, od.moved_from, $3)
FROM user_saved_concerts od
WHERE od.dedup_key = $1 AND nw.dedup_key = $2 AND nw.user_id = od.user_id
`, oldKey, newKey, oldDay); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
DELETE FROM user_saved_concerts od
WHERE od.dedup_key = $1
  AND EXISTS (SELECT 1 FROM user_saved_concerts nw WHERE nw.user_id = od.user_id AND nw.dedup_key = $2)
`, oldKey, newKey); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
UPDATE user_saved_concerts SET dedup_key = $2, moved_from = COALESCE(moved_from, $3) WHERE dedup_key = $1
`, oldKey, newKey, oldDay); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	BumpShowGeneration()
	return nil
}

// showGeneration changes whenever a stored show's status changes or a show is
// replaced, so a cache built from stored rows can tell it is out of date. One
// server process holds the feed's snapshot cache, so a counter here is enough.
var showGeneration atomic.Uint64

// ShowGeneration is read before loading rows into a cache and stored with them.
func ShowGeneration() uint64 { return showGeneration.Load() }

// BumpShowGeneration marks every cache built from earlier reads as stale.
func BumpShowGeneration() { showGeneration.Add(1) }

// maxSupersededHops bounds following a chain of moves (a show moved twice).
const maxSupersededHops = 5

// ResolveSuperseded follows a replaced key to the row that replaced it, so
// saving or unsaving a stale key acts on the show it became. A key nothing
// replaced is returned unchanged.
func ResolveSuperseded(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, key string) (string, error) {
	for i := 0; i < maxSupersededHops; i++ {
		var next *string
		err := q.QueryRow(ctx, `SELECT superseded_by FROM concerts WHERE dedup_key = $1`, key).Scan(&next)
		if err != nil {
			if errors.Is(err, ErrNoRows) {
				return key, nil
			}
			return "", err
		}
		if next == nil || *next == "" {
			return key, nil
		}
		key = *next
	}
	return key, nil
}

// Status notice kinds. The on-sale reminder's is NoticeOnSale.
const (
	NoticeCanceled  = "canceled"
	NoticePostponed = "postponed"
)

// NoticeWindow is how recent a status change must be to be announced to
// someone who saved the show earlier: switching push on in May must not
// bring April's cancellations.
const NoticeWindow = 48 * time.Hour

// OwedNotice is one notice a person is owed on one channel.
type OwedNotice struct {
	UserID   uuid.UUID
	Channel  Channel
	DedupKey string
	Kind     string // the show's current status: NoticeCanceled or NoticePostponed
	Data     []byte // concerts.data
}

// ListOwedShowNotices asks who is owed a notice at now: for each saved show
// whose status is canceled or postponed, that changed after the person saved
// it and within NoticeWindow, that is still upcoming and not replaced, on a
// channel whose alert switch is on, with no ledger row for that kind and
// channel. The hourly sweep asks it of everyone (userID is uuid.Nil), and the
// job that sends asks it again of one person and channel, so what is sent is
// always what is owed at that moment.
//
// The channels are the ones the show's alerts already use (instant_notify_opt_in
// with an address; push_opt_in). The weekly digest's switch does not count: it
// asks for a weekly list, not for news.
//
// channel is "" for both.
func ListOwedShowNotices(ctx context.Context, pool *pgxpool.Pool, now time.Time, userID uuid.UUID, channel Channel) ([]OwedNotice, error) {
	const q = `
SELECT s.user_id, ch.channel, s.dedup_key, c.status, c.data
FROM user_saved_concerts s
JOIN concerts c ON c.dedup_key = s.dedup_key
JOIN users u ON u.id = s.user_id
CROSS JOIN (VALUES ('email'), ('push')) AS ch(channel)
WHERE c.status IN ('canceled', 'postponed')
  AND c.superseded_by IS NULL
  AND c.status_changed_at > s.saved_at
  AND c.status_changed_at > $1::timestamptz - make_interval(secs => $2)
  AND c.event_date > $1
  AND (($3::uuid) = '00000000-0000-0000-0000-000000000000'::uuid OR s.user_id = $3)
  AND ($4::text = '' OR ch.channel = $4::text)
  AND ((ch.channel = 'email' AND u.instant_notify_opt_in AND COALESCE(u.email, '') <> '')
    OR (ch.channel = 'push' AND u.push_opt_in))
  AND NOT EXISTS (
    SELECT 1 FROM user_show_notices n
    WHERE n.user_id = s.user_id AND n.dedup_key = s.dedup_key
      AND n.kind = c.status AND n.channel = ch.channel)
ORDER BY s.user_id, ch.channel, c.event_date, s.dedup_key
`
	rows, err := pool.Query(ctx, q, now, NoticeWindow.Seconds(), userID, string(channel))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OwedNotice
	for rows.Next() {
		var o OwedNotice
		var ch string
		if err := rows.Scan(&o.UserID, &ch, &o.DedupKey, &o.Kind, &o.Data); err != nil {
			return nil, err
		}
		o.Channel = Channel(ch)
		out = append(out, o)
	}
	return out, rows.Err()
}

// NoticeKey names one ledger row's show and kind.
type NoticeKey struct {
	DedupKey string
	Kind     string
}

// RecordShowNotices writes the ledger for what was actually sent. Idempotent.
// Called after the send, never before: a failed send must stay owed so the next
// sweep retries it (CFI-7).
//
// An on-sale reminder is also recorded under the key its show has by now, so a
// move that lands during the send does not leave the new key owed (CF-B44b).
func RecordShowNotices(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, ch Channel, keys []NoticeKey) error {
	if len(keys) == 0 {
		return nil
	}
	var onSale []string
	for _, k := range keys {
		if k.Kind == NoticeOnSale {
			onSale = append(onSale, k.DedupKey)
		}
	}
	if len(onSale) == 0 {
		return insertShowNotices(ctx, pool, userID, ch, keys)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The share lock orders this against MoveSaves: either this waits for the
	// move and reads the new key, or the move's UPDATE waits for these rows and
	// then copies them. In dedup_key order, as UpsertConcerts locks.
	if _, err := tx.Exec(ctx,
		`SELECT dedup_key FROM concerts WHERE dedup_key = ANY($1) ORDER BY dedup_key FOR SHARE`, onSale); err != nil {
		return err
	}
	all := append([]NoticeKey(nil), keys...)
	for _, k := range onSale {
		now, err := ResolveSuperseded(ctx, tx, k)
		if err != nil {
			return err
		}
		if now != k {
			all = append(all, NoticeKey{DedupKey: now, Kind: NoticeOnSale})
		}
	}
	if err := insertShowNotices(ctx, tx, userID, ch, all); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func insertShowNotices(ctx context.Context, db interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, userID uuid.UUID, ch Channel, keys []NoticeKey) error {
	dk := make([]string, len(keys))
	kinds := make([]string, len(keys))
	for i, k := range keys {
		dk[i], kinds[i] = k.DedupKey, k.Kind
	}
	const q = `
INSERT INTO user_show_notices (user_id, dedup_key, kind, channel)
SELECT $1, k, kd, $2 FROM unnest($3::text[], $4::text[]) AS t(k, kd)
ON CONFLICT (user_id, dedup_key, kind, channel) DO NOTHING
`
	_, err := db.Exec(ctx, q, userID, string(ch), dk, kinds)
	return err
}

// PruneShowNotices drops ledger rows whose show is gone from concerts: with no
// row there is no change to announce, and the table would otherwise only grow.
func PruneShowNotices(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	const q = `
DELETE FROM user_show_notices n
WHERE NOT EXISTS (SELECT 1 FROM concerts c WHERE c.dedup_key = n.dedup_key)
`
	tag, err := pool.Exec(ctx, q)
	return tag.RowsAffected(), err
}
