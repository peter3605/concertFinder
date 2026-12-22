package db

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The one reminder before tickets go on sale (CF-B44b; docs/specs/on-sale.md
// "Reminders"). Its ledger is user_show_notices with kind on_sale, written with
// RecordShowNotices after the send.

// NoticeOnSale is the ledger kind of an on-sale reminder.
const NoticeOnSale = "on_sale"

// OnSaleQuery is what ListOwedOnSaleReminders is asked.
type OnSaleQuery struct {
	Now  time.Time
	Lead time.Duration // how long before the on-sale a reminder is owed
	// UserID is uuid.Nil for everyone, Channel "" for both.
	UserID  uuid.UUID
	Channel Channel
	// Current is every saved place that counts: home, and the extra cities of
	// accounts that may have them. A snapshot of any other place is one the
	// person left.
	Current []CurrentLocationKey
	// FallbackKey is the current place of a person who has saved no location.
	FallbackKey string
}

// ListOwedOnSaleReminders asks who is owed a reminder: a show whose public
// on-sale is after Now and no more than Lead away, that is upcoming, not
// replaced, canceled or postponed, and that the person saved, or holds in a
// current snapshot under an artist they have an alert for. Only on channels
// whose alert switch is on, and only if no show of the same night (event_key)
// was already reminded on that channel. A replaced row counts for its old night
// only towards shows sharing a Ticketmaster event ID with it, or a show that
// moved away would silence whatever is booked there next. The sweep and the
// send both ask it, so what is sent is what is owed at that moment. Kind is
// NoticeOnSale.
//
// The body's sales.public_start must equal on_sale_at: a release without
// CF-B44 rewrites the body and leaves the column, so after a rollback they can
// disagree, and a stale time must not be announced.
func ListOwedOnSaleReminders(ctx context.Context, pool *pgxpool.Pool, q OnSaleQuery) ([]OwedNotice, error) {
	const query = `
WITH due AS (
  SELECT c.dedup_key, c.event_key, c.tm_event_ids, c.on_sale_at, c.data
  FROM concerts c
  WHERE c.on_sale_at > $1::timestamptz
    AND c.on_sale_at <= $1::timestamptz + make_interval(secs => $2)
    AND c.event_date > $1::timestamptz
    AND c.superseded_by IS NULL
    AND (c.status IS NULL OR c.status NOT IN ('canceled', 'postponed'))
    AND (c.data -> 'sales' ->> 'public_start')::timestamptz = c.on_sale_at
),
places AS (
  SELECT * FROM unnest($5::uuid[], $6::text[]) AS p(user_id, location_key)
),
wanted AS (
  SELECT s.user_id, d.dedup_key
  FROM due d
  JOIN user_saved_concerts s ON s.dedup_key = d.dedup_key
  UNION
  SELECT a.user_id, d.dedup_key
  FROM due d
  JOIN user_concert_snapshots sn ON d.dedup_key = ANY (sn.dedup_keys)
  JOIN user_subscribed_artists a
    ON a.user_id = sn.user_id AND a.spotify_artist_id = sn.artist_refs -> d.dedup_key ->> 'id'
  WHERE EXISTS (SELECT 1 FROM places p WHERE p.user_id = sn.user_id AND p.location_key = sn.location_key)
     OR (sn.location_key = $7
         AND NOT EXISTS (SELECT 1 FROM user_locations ul WHERE ul.user_id = sn.user_id))
)
SELECT w.user_id, ch.channel, d.dedup_key, d.data
FROM wanted w
JOIN due d ON d.dedup_key = w.dedup_key
JOIN users u ON u.id = w.user_id
CROSS JOIN (VALUES ('email'), ('push')) AS ch(channel)
WHERE (($3::uuid) = '00000000-0000-0000-0000-000000000000'::uuid OR w.user_id = $3)
  AND ($4::text = '' OR ch.channel = $4::text)
  AND ((ch.channel = 'email' AND u.instant_notify_opt_in AND COALESCE(u.email, '') <> '')
    OR (ch.channel = 'push' AND u.push_opt_in))
  AND NOT EXISTS (
    SELECT 1 FROM user_show_notices n
    LEFT JOIN concerts o ON o.dedup_key = n.dedup_key
    WHERE n.user_id = w.user_id AND n.kind = 'on_sale' AND n.channel = ch.channel
      AND (n.dedup_key = d.dedup_key
        OR (o.event_key = d.event_key
          AND (o.superseded_by IS NULL OR o.tm_event_ids && d.tm_event_ids))))
ORDER BY w.user_id, ch.channel, d.on_sale_at, d.dedup_key
`
	users := make([]uuid.UUID, len(q.Current))
	keys := make([]string, len(q.Current))
	for i, k := range q.Current {
		users[i], keys[i] = k.UserID, k.LocationKey
	}
	rows, err := pool.Query(ctx, query, q.Now, q.Lead.Seconds(), q.UserID, string(q.Channel), users, keys, q.FallbackKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OwedNotice
	for rows.Next() {
		o := OwedNotice{Kind: NoticeOnSale}
		var ch string
		if err := rows.Scan(&o.UserID, &ch, &o.DedupKey, &o.Data); err != nil {
			return nil, err
		}
		o.Channel = Channel(ch)
		out = append(out, o)
	}
	return out, rows.Err()
}
