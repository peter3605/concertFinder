package db_test

import (
	"context"
	"os"
	"testing"
	"time"

	. "github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
)

// Migration 0038 (CF-B44a): down and up over filled-in rows, and the release
// before it working on the migrated table (CFI-10).
func TestOnSaleMigrationAndThePreviousReleasesUpsert(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	asOf := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	day := asOf.AddDate(0, 3, 0)
	onSale := asOf.AddDate(0, 0, 9)
	if err := UpsertConcerts(ctx, pool, []ConcertRow{{DedupKey: "ro", Data: []byte(`{"sales":{}}`), EventDate: day,
		AsOf: asOf, TMEventIDs: []string{"E1"}, OnSaleAt: onSale}}); err != nil {
		t.Fatal(err)
	}

	// The previous release's two statements, verbatim.
	const oldListed = `
INSERT INTO concerts (dedup_key, data, event_date, updated_at, status, status_changed_at, as_of, tm_event_ids, event_key, tm_lineup)
SELECT k, d::jsonb, dt, now(), NULLIF(st, ''),
       CASE WHEN st <> '' THEN now() END,
       ao,
       CASE WHEN ids = '' THEN '{}'::text[] ELSE string_to_array(ids, $7) END,
       NULLIF(ek, ''),
       NULLIF(ARRAY(SELECT x FROM jsonb_array_elements_text(lu::jsonb) WITH ORDINALITY AS a(x, n) ORDER BY n), '{}')
FROM unnest($1::text[], $2::jsonb[], $3::timestamptz[], $4::text[], $5::timestamptz[], $6::text[], $8::text[], $9::text[])
     AS t(k, d, dt, st, ao, ids, ek, lu)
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
  tm_lineup  = COALESCE(EXCLUDED.tm_lineup, concerts.tm_lineup),
  tm_event_ids = ARRAY(SELECT DISTINCT e FROM unnest(concerts.tm_event_ids || EXCLUDED.tm_event_ids) AS e ORDER BY e),
  superseded_by = CASE
      WHEN concerts.superseded_by IS NULL THEN NULL
      WHEN EXCLUDED.as_of > (SELECT n.as_of FROM concerts n WHERE n.dedup_key = concerts.superseded_by) THEN NULL
      ELSE concerts.superseded_by END
WHERE concerts.as_of IS NULL OR EXCLUDED.as_of >= concerts.as_of
RETURNING dedup_key, COALESCE(status, ''), COALESCE(superseded_by, '')
`
	const oldUnlisted = `
INSERT INTO concerts (dedup_key, data, event_date, updated_at, event_key)
SELECT k, d::jsonb, dt, now(), NULLIF(ek, '')
FROM unnest($1::text[], $2::jsonb[], $3::timestamptz[], $4::text[]) AS t(k, d, dt, ek)
ON CONFLICT (dedup_key) DO UPDATE SET
  data = (EXCLUDED.data - 'status') || CASE WHEN concerts.status IS NULL THEN '{}'::jsonb
                                             ELSE jsonb_build_object('status', concerts.status) END,
  event_date = EXCLUDED.event_date,
  event_key = COALESCE(EXCLUDED.event_key, concerts.event_key),
  updated_at = now()
`
	keys, bodies, dates := []string{"ro", "ro-new"}, [][]byte{[]byte(`{"v":1}`), []byte(`{"v":1}`)}, []time.Time{day, day}
	later := asOf.Add(time.Minute)
	if _, err := pool.Exec(ctx, oldListed, keys, bodies, dates, []string{"", ""}, []*time.Time{&later, &later},
		[]string{"E1", "E2"}, ",", []string{"k", "k"}, []string{"[]", "[]"}); err != nil {
		t.Fatalf("previous release's listed upsert: %v", err)
	}
	if _, err := pool.Exec(ctx, oldUnlisted, keys, bodies, dates, []string{"k", "k"}); err != nil {
		t.Fatalf("previous release's fallback upsert: %v", err)
	}

	for _, f := range []string{"down", "up"} {
		body, err := os.ReadFile("../../migrations/0038_on_sale." + f + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var cols, idx int
		if err := pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'concerts' AND column_name = 'on_sale_at' AND is_nullable = 'YES'),
			(SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'concerts_on_sale_at_idx' AND indexdef LIKE '%WHERE (on_sale_at IS NOT NULL)%')`).Scan(&cols, &idx); err != nil {
			t.Fatal(err)
		}
		want := 0
		if f == "up" {
			want = 1
		}
		if cols != want || idx != want {
			t.Errorf("after %s: %d columns, %d indexes, want %d", f, cols, idx, want)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM concerts WHERE dedup_key IN ('ro', 'ro-new')`).Scan(&n); err != nil || n != 2 {
		t.Errorf("rows after down and up = %d, %v", n, err)
	}
}
