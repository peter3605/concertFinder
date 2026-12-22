// Package db access for the normalized concerts table (0012). Each concert
// (identified by dedup_key) is stored once in `concerts`; user_concert_snapshots
// holds arrays of dedup_keys pointing at these rows.
package db

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UpsertConcerts stores or refreshes a batch of concerts. Callers pass raw
// JSON-serialized bodies alongside their event dates so this layer stays
// concert-shape-agnostic.
type ConcertRow struct {
	DedupKey  string
	Data      []byte    // serialized concerts.Concert
	EventDate time.Time // pulled out for indexed range queries

	// What Ticketmaster said about the show and when (CF-B43). Zero values are
	// "normal", "unknown" and "none": a row built without them stores NULLs and
	// an empty ID list, which is what the release before this wrote.
	Status     string    // "canceled" | "postponed" | "rescheduled" | ""
	AsOf       time.Time // zero = oldest, and always overwritten by a dated answer
	TMEventIDs []string
	// EventKey is concerts.EventKey of the show, stored so the public page can
	// find it (CF-B45a). Empty stores nothing and keeps what the row has.
	EventKey string
	// TMLineup is the attraction names of the listings merged into the row. The
	// newest answer replaces what is stored, an empty one leaves it, and a row no
	// listing vouches for (NoListing) never writes it. It is the page's only
	// source of artist names.
	TMLineup []string
	// OnSaleAt is the public on-sale time, the body's sales.public_start, stored
	// for the reminder's query (CF-B44). Zero stores null.
	OnSaleAt time.Time
	// NoListing is set for a row with no Ticketmaster event ID, which no listing vouches for (the
	// fallback chain's). Such an answer says nothing about status, IDs or a
	// replacement, so the upsert keeps what is stored for those.
	NoListing bool

	// ArtistKey (the normalized artist name) and LocalDay are not stored: they
	// are what recognising a moved show compares, and are computed where
	// concerts.Normalize and Concert.LocalDay live. See concerts.ApplyMoves.
	ArtistKey string
	LocalDay  string
}

// UpsertConcerts inserts / updates a batch of concert rows. Uses UNNEST for
// efficiency vs N individual INSERTs.
//
// Both statements run in one transaction, and what a cached feed must not
// outlive is decided from what the write really changed: the stored status or
// superseded_by of a row that already existed, or a sales object it already had
// (CF-B44; learning one for the first time does not count, or every first scan
// after a deploy would empty the cache). The rows are read FOR UPDATE in
// key order first (so two scans storing one show take turns rather than both
// seeing the old value) and compared with what the upsert RETURNs; a row the
// guard left alone returns nothing and counts for nothing. The generation moves
// after the commit, so no reader sees the bump before the rows (CF-B43).
func UpsertConcerts(ctx context.Context, pool *pgxpool.Pool, rows []ConcertRow) error {
	if len(rows) == 0 {
		return nil
	}
	var listed, unlisted []ConcertRow
	for _, r := range rows {
		if r.NoListing {
			unlisted = append(unlisted, r)
		} else {
			listed = append(listed, r)
		}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Every key of the batch, listed or not, is locked in one ordered
	// statement: two scans that cross (each lists what the other has as
	// fallback-only) would otherwise take the same rows in opposite orders and
	// deadlock.
	allKeys := make([]string, len(rows))
	for i, r := range rows {
		allKeys[i] = r.DedupKey
	}
	before, err := lockShown(ctx, tx, allKeys)
	if err != nil {
		return err
	}
	changed, err := upsertListed(ctx, tx, listed, before)
	if err != nil {
		return err
	}
	if err := upsertUnlisted(ctx, tx, unlisted); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if changed {
		BumpShowGeneration()
	}
	return nil
}

// shown is what a feed reads off a stored row besides its body.
type shown struct{ status, supersededBy, sales string }

// lockShown reads what a feed shows off each existing row, locking them in key
// order.
func lockShown(ctx context.Context, tx pgx.Tx, keys []string) (map[string]shown, error) {
	before := map[string]shown{}
	locked, err := tx.Query(ctx, `
SELECT dedup_key, COALESCE(status, ''), COALESCE(superseded_by, ''), COALESCE(data->>'sales', '') FROM concerts
WHERE dedup_key = ANY($1::text[]) ORDER BY dedup_key FOR UPDATE`, keys)
	if err != nil {
		return nil, err
	}
	defer locked.Close()
	for locked.Next() {
		var k string
		var sh shown
		if err := locked.Scan(&k, &sh.status, &sh.supersededBy, &sh.sales); err != nil {
			return nil, err
		}
		before[k] = sh
	}
	return before, locked.Err()
}

func upsertListed(ctx context.Context, tx pgx.Tx, rows []ConcertRow, before map[string]shown) (changed bool, err error) {
	if len(rows) == 0 {
		return false, nil
	}
	keys := make([]string, len(rows))
	datas := make([][]byte, len(rows))
	dates := make([]time.Time, len(rows))
	statuses := make([]string, len(rows))
	asOfs := make([]*time.Time, len(rows))
	// One text per row, ids joined by a character no Ticketmaster ID holds, so
	// the whole batch is still a handful of flat arrays (pgx has no array of
	// arrays).
	ids := make([]string, len(rows))
	eventKeys := make([]string, len(rows))
	// One JSON array per row for the same reason: a name may hold any character,
	// so no separator is safe.
	lineups := make([]string, len(rows))
	onSales := make([]*time.Time, len(rows))
	for i, r := range rows {
		if !r.OnSaleAt.IsZero() {
			t := r.OnSaleAt
			onSales[i] = &t
		}
		eventKeys[i] = r.EventKey
		lineups[i] = "[]"
		if len(r.TMLineup) > 0 {
			b, err := json.Marshal(r.TMLineup)
			if err != nil {
				return false, err
			}
			lineups[i] = string(b)
		}
		keys[i] = r.DedupKey
		datas[i] = r.Data
		dates[i] = r.EventDate
		statuses[i] = r.Status
		if !r.AsOf.IsZero() {
			t := r.AsOf
			asOfs[i] = &t
		}
		ids[i] = strings.Join(r.TMEventIDs, idSep)
	}
	// The whole row is left alone when the stored one is from a newer
	// Ticketmaster answer: listings are cached for 12 hours per artist and
	// place, so a scan can carry a status older than the one already stored,
	// and without this a canceled show would flicker back to normal. A NULL
	// as_of is the oldest answer there is.
	//
	// status_changed_at moves only when the stored status changes to a status;
	// going back to normal keeps it, and a later cancellation sets it again.
	// Over a row whose as_of is NULL (stored before this release knew about
	// status, or by the fallback chain) the status is stored and the time is
	// left alone: nobody knew the status before, so learning it is not news,
	// and a deploy must not announce cancellations that are weeks old.
	// A newer upsert of a replaced row clears superseded_by only when it is
	// newer than the row that replaced it, so an older cached listing of the
	// old date cannot move a show back.
	const q = `
INSERT INTO concerts (dedup_key, data, event_date, updated_at, status, status_changed_at, as_of, tm_event_ids, event_key, tm_lineup, on_sale_at)
SELECT k, d::jsonb, dt, now(), NULLIF(st, ''),
       CASE WHEN st <> '' THEN now() END,
       ao,
       CASE WHEN ids = '' THEN '{}'::text[] ELSE string_to_array(ids, $7) END,
       NULLIF(ek, ''),
       NULLIF(ARRAY(SELECT x FROM jsonb_array_elements_text(lu::jsonb) WITH ORDINALITY AS a(x, n) ORDER BY n), '{}'),
       os
FROM unnest($1::text[], $2::jsonb[], $3::timestamptz[], $4::text[], $5::timestamptz[], $6::text[], $8::text[], $9::text[], $10::timestamptz[])
     AS t(k, d, dt, st, ao, ids, ek, lu, os)
ON CONFLICT (dedup_key) DO UPDATE SET
  data       = EXCLUDED.data,
  event_date = EXCLUDED.event_date,
  updated_at = now(),
  event_key  = COALESCE(EXCLUDED.event_key, concerts.event_key),
  status_changed_at = CASE
      WHEN EXCLUDED.status IS NOT NULL AND EXCLUDED.status IS DISTINCT FROM concerts.status
           AND concerts.as_of IS NOT NULL THEN now()
      ELSE concerts.status_changed_at END,
  status     = EXCLUDED.status,
  as_of      = EXCLUDED.as_of,
  on_sale_at = EXCLUDED.on_sale_at,
  tm_lineup  = COALESCE(EXCLUDED.tm_lineup, concerts.tm_lineup),
  tm_event_ids = ARRAY(SELECT DISTINCT e FROM unnest(concerts.tm_event_ids || EXCLUDED.tm_event_ids) AS e ORDER BY e),
  superseded_by = CASE
      WHEN concerts.superseded_by IS NULL THEN NULL
      WHEN EXCLUDED.as_of > (SELECT n.as_of FROM concerts n WHERE n.dedup_key = concerts.superseded_by) THEN NULL
      ELSE concerts.superseded_by END
WHERE concerts.as_of IS NULL OR EXCLUDED.as_of >= concerts.as_of
RETURNING dedup_key, COALESCE(status, ''), COALESCE(superseded_by, ''), COALESCE(data->>'sales', '')
`
	written, err := tx.Query(ctx, q, keys, datas, dates, statuses, asOfs, ids, idSep, eventKeys, lineups, onSales)
	if err != nil {
		return false, err
	}
	defer written.Close()
	for written.Next() {
		var k string
		var sh shown
		if err := written.Scan(&k, &sh.status, &sh.supersededBy, &sh.sales); err != nil {
			return false, err
		}
		old, existed := before[k]
		if existed && (old.status != sh.status || old.supersededBy != sh.supersededBy ||
			(old.sales != "" && old.sales != sh.sales)) {
			changed = true
		}
	}
	return changed, written.Err()
}

// upsertUnlisted stores rows no Ticketmaster listing vouches for. It writes the
// body, but the body's status and sales are the stored ones, and the status
// columns, the event IDs, as_of, on_sale_at and any replacement stay as they are: the fallback chain
// knows nothing about them, so a canceled show only it finds stays canceled
// (CF-B43).
func upsertUnlisted(ctx context.Context, tx pgx.Tx, rows []ConcertRow) error {
	if len(rows) == 0 {
		return nil
	}
	keys := make([]string, len(rows))
	datas := make([][]byte, len(rows))
	dates := make([]time.Time, len(rows))
	eventKeys := make([]string, len(rows))
	for i, r := range rows {
		keys[i], datas[i], dates[i], eventKeys[i] = r.DedupKey, r.Data, r.EventDate, r.EventKey
	}
	const q = `
INSERT INTO concerts (dedup_key, data, event_date, updated_at, event_key)
SELECT k, d::jsonb, dt, now(), NULLIF(ek, '')
FROM unnest($1::text[], $2::jsonb[], $3::timestamptz[], $4::text[]) AS t(k, d, dt, ek)
ON CONFLICT (dedup_key) DO UPDATE SET
  data = (EXCLUDED.data - 'status' - 'sales')
         || CASE WHEN concerts.status IS NULL THEN '{}'::jsonb
                 ELSE jsonb_build_object('status', concerts.status) END
         || CASE WHEN concerts.data ? 'sales' THEN jsonb_build_object('sales', concerts.data->'sales')
                 ELSE '{}'::jsonb END,
  event_date = EXCLUDED.event_date,
  event_key = COALESCE(EXCLUDED.event_key, concerts.event_key),
  updated_at = now()
`
	_, err := tx.Exec(ctx, q, keys, datas, dates, eventKeys)
	return err
}

// idSep joins Ticketmaster event IDs for the batch upsert. IDs are
// alphanumeric, so a comma cannot appear inside one.
const idSep = ","

// GetConcertsByDedupKeys returns the raw JSON bodies for the given keys,
// in the order Postgres returns them (which is not the input order — the
// caller is responsible for reassembling display order if needed).
func GetConcertsByDedupKeys(ctx context.Context, pool *pgxpool.Pool, keys []string) ([][]byte, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	// A row a moved show replaced is not a show any more: its saves moved with
	// it, and the feed, digest, alerts and push all load through here (CF-B43).
	const q = `SELECT data FROM concerts WHERE dedup_key = ANY($1::text[]) AND superseded_by IS NULL`
	rows, err := pool.Query(ctx, q, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([][]byte, 0, len(keys))
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// CanceledKeys returns which of the given keys are canceled right now. The
// digest, the instant alert and push each ask it again just before sending, so
// a show canceled between choosing and sending is never announced as new.
func CanceledKeys(ctx context.Context, pool *pgxpool.Pool, keys []string) (map[string]struct{}, error) {
	out := map[string]struct{}{}
	if len(keys) == 0 {
		return out, nil
	}
	const q = `SELECT dedup_key FROM concerts WHERE dedup_key = ANY($1::text[]) AND status = 'canceled'`
	rows, err := pool.Query(ctx, q, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = struct{}{}
	}
	return out, rows.Err()
}
