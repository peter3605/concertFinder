package db

import (
	"context"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Reads for the public share page (CF-B45a, docs/specs/share-page.md). They
// touch `concerts` and nothing else: no user table, so there is no person for
// a page to leak (CFI-5).

// ShowRow is a stored show as the public page reads it: the body, and what
// Ticketmaster said about it and when, which is how the page tells a stale row
// from a newer one.
type ShowRow struct {
	DedupKey string
	Data     []byte
	AsOf     *time.Time // nil: no Ticketmaster answer has dated it
	EventIDs []string
	Lineup   []string
}

const showRowColumns = `dedup_key, data, as_of, tm_event_ids, COALESCE(tm_lineup, '{}')`

func collectShowRows(rows pgx.Rows) ([]ShowRow, error) {
	defer rows.Close()
	var out []ShowRow
	for rows.Next() {
		var r ShowRow
		if err := rows.Scan(&r.DedupKey, &r.Data, &r.AsOf, &r.EventIDs, &r.Lineup); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ShowRowsByEventKey returns the live rows (not replaced by a moved show) that
// carry the event key, in key order so a bill reads the same on every request.
func ShowRowsByEventKey(ctx context.Context, pool *pgxpool.Pool, eventKey string) ([]ShowRow, error) {
	rows, err := pool.Query(ctx,
		`SELECT `+showRowColumns+` FROM concerts WHERE event_key = $1 AND superseded_by IS NULL ORDER BY dedup_key`, eventKey)
	if err != nil {
		return nil, err
	}
	return collectShowRows(rows)
}

// ReplacementRowsFor returns the rows that rows of this event key were replaced
// by: the direct replacement, whether or not it was itself replaced since. The
// page follows one step per request, so a show moved twice reaches the live
// page in two redirects.
func ReplacementRowsFor(ctx context.Context, pool *pgxpool.Pool, eventKey string) ([]ShowRow, error) {
	rows, err := pool.Query(ctx, `
SELECT DISTINCT n.dedup_key, n.data, n.as_of, n.tm_event_ids, COALESCE(n.tm_lineup, '{}')
FROM concerts o JOIN concerts n ON n.dedup_key = o.superseded_by
WHERE o.event_key = $1 AND o.superseded_by IS NOT NULL
ORDER BY n.as_of DESC NULLS LAST, n.dedup_key`, eventKey)
	if err != nil {
		return nil, err
	}
	return collectShowRows(rows)
}

// KeylessConcert is a stored row that has no event key yet.
type KeylessConcert struct {
	DedupKey string
	Data     []byte
}

// ConcertsWithoutEventKey returns up to limit rows with a NULL event_key whose
// dedup_key sorts after `after`. Paging by key, not by "still NULL", is what
// lets the fill step past a body it cannot read instead of asking for it again
// forever.
func ConcertsWithoutEventKey(ctx context.Context, pool *pgxpool.Pool, after string, limit int) ([]KeylessConcert, error) {
	rows, err := pool.Query(ctx, `
SELECT dedup_key, data FROM concerts
WHERE event_key IS NULL AND dedup_key > $1 ORDER BY dedup_key LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KeylessConcert
	for rows.Next() {
		var c KeylessConcert
		if err := rows.Scan(&c.DedupKey, &c.Data); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetEventKeys stores event keys (dedup_key to event_key) on rows that still
// have none. A row a scan keyed in the meantime keeps its own.
//
// The rows are locked first, in dedup_key order, as UpsertConcerts locks them:
// an UPDATE joined to an unordered set takes row locks in whatever order the
// join produces, and two writers taking the same rows in opposite orders
// deadlock, which kills either the scan's write or this one.
func SetEventKeys(ctx context.Context, pool *pgxpool.Pool, keys map[string]string) error {
	if len(keys) == 0 {
		return nil
	}
	dedup := make([]string, 0, len(keys))
	for d := range keys {
		dedup = append(dedup, d)
	}
	sort.Strings(dedup)
	ev := make([]string, len(dedup))
	for i, d := range dedup {
		ev[i] = keys[d]
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx,
		`SELECT 1 FROM concerts WHERE dedup_key = ANY($1::text[]) ORDER BY dedup_key FOR UPDATE`, dedup); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
UPDATE concerts c SET event_key = t.ek
FROM unnest($1::text[], $2::text[]) AS t(dk, ek)
WHERE c.dedup_key = t.dk AND c.event_key IS NULL`, dedup, ev); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
