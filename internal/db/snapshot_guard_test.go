package db_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	. "github.com/peterho/concertfinder/internal/db"
)

// A snapshot is written only for a current place (CF-B49): docs/specs/cities.md,
// "Scans and jobs".

type place struct{ lat, lng float64 }

var (
	homeAt     = place{40.7128, -74.006}
	cityAt     = place{41.8781, -87.6298}
	otherAt    = place{34.0522, -118.2437}
	fallbackAt = place{39.2904, -76.6122}
)

func guardKey(c UserCity) string {
	return fmt.Sprintf("%.4f,%.4f,%d", c.Latitude, c.Longitude, c.RadiusMiles)
}

func (p place) key() string {
	return guardKey(UserCity{Latitude: p.lat, Longitude: p.lng, RadiusMiles: 50})
}

type guardEnv struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
}

func newGuardEnv(t *testing.T) guardEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return guardEnv{t: t, ctx: ctx, pool: testPool(t)}
}

func (e guardEnv) home(u uuid.UUID, p place) {
	e.t.Helper()
	if err := UpsertUserLocation(e.ctx, e.pool, UserLocation{UserID: u, Latitude: p.lat, Longitude: p.lng, RadiusMiles: 50}); err != nil {
		e.t.Fatal(err)
	}
}

func (e guardEnv) city(u uuid.UUID, p place) uuid.UUID {
	e.t.Helper()
	c, err := AddUserCity(e.ctx, e.pool, UserCity{UserID: u, Latitude: p.lat, Longitude: p.lng, RadiusMiles: 50, Label: "City"}, p.key(), 20)
	if err != nil {
		e.t.Fatal(err)
	}
	return c.ID
}

func (e guardEnv) remove(u, id uuid.UUID) {
	e.t.Helper()
	ok, err := DeleteUserCity(e.ctx, e.pool, u, id, guardKey)
	if err != nil || !ok {
		e.t.Fatalf("delete city: %v %v", ok, err)
	}
}

// writers are the two functions that put a row in user_concert_snapshots.
var writers = []struct {
	name  string
	write func(e guardEnv, u uuid.UUID, p place) (bool, error)
}{
	{"upsert", func(e guardEnv, u uuid.UUID, p place) (bool, error) {
		return UpsertConcertSnapshot(e.ctx, e.pool, ConcertSnapshot{
			UserID: u, LocationKey: p.key(), DedupKeys: []string{"show"}, ComputedAt: time.Now(), Complete: true,
		}, false, guardKey, fallbackAt.key())
	}},
	{"quota wait", func(e guardEnv, u uuid.UUID, p place) (bool, error) {
		return MarkSnapshotQuotaWait(e.ctx, e.pool, u, p.key(), time.Now().Add(time.Hour), false, guardKey, fallbackAt.key())
	}},
}

// expect runs a write and checks both what it reports and what is stored.
func (e guardEnv) expect(w int, u uuid.UUID, p place, want bool) {
	e.t.Helper()
	wrote, err := writers[w].write(e, u, p)
	if err != nil {
		e.t.Fatalf("%s: %v", writers[w].name, err)
	}
	if wrote != want {
		e.t.Errorf("%s at %s: wrote = %v, want %v", writers[w].name, p.key(), wrote, want)
	}
	if got := e.stored(u, p); got != want {
		e.t.Errorf("%s at %s: stored = %v, want %v", writers[w].name, p.key(), got, want)
	}
}

func (e guardEnv) stored(u uuid.UUID, p place) bool {
	e.t.Helper()
	_, hit, err := GetConcertSnapshot(e.ctx, e.pool, u, p.key())
	if err != nil {
		e.t.Fatal(err)
	}
	return hit
}

func TestSnapshotWrittenOnlyForACurrentPlace(t *testing.T) {
	e := newGuardEnv(t)
	for w := range writers {
		t.Run(writers[w].name, func(t *testing.T) {
			e := guardEnv{t: t, ctx: e.ctx, pool: e.pool}

			// A removed city, and the same city added again.
			u := insertUser(t, e.pool, "")
			e.home(u, homeAt)
			id := e.city(u, cityAt)
			e.remove(u, id)
			e.expect(w, u, cityAt, false)
			e.city(u, cityAt)
			e.expect(w, u, cityAt, true)

			// Another person's places make nothing current.
			other := insertUser(t, e.pool, "")
			e.home(other, otherAt)
			e.expect(w, u, otherAt, false)
			e.expect(w, other, cityAt, false)

			// No saved home: the fallback is the place, until there is one.
			none := insertUser(t, e.pool, "")
			e.expect(w, none, homeAt, false)
			e.expect(w, none, fallbackAt, true)
			saved := insertUser(t, e.pool, "")
			e.home(saved, homeAt)
			e.expect(w, saved, fallbackAt, false)
			// An extra city alone is not a home.
			cityOnly := insertUser(t, e.pool, "")
			e.city(cityOnly, cityAt)
			e.expect(w, cityOnly, fallbackAt, true)

			// No such user: nothing, and no error.
			e.expect(w, uuid.New(), fallbackAt, false)
		})
	}
}

func TestSharedSnapshotSurvivesARemoval(t *testing.T) {
	e := newGuardEnv(t)
	for name, setup := range map[string]func(u uuid.UUID) uuid.UUID{
		"shared with home": func(u uuid.UUID) uuid.UUID {
			e.home(u, cityAt)
			return e.city(u, cityAt)
		},
		"shared with another city": func(u uuid.UUID) uuid.UUID {
			e.home(u, homeAt)
			e.city(u, cityAt)
			return e.city(u, cityAt)
		},
	} {
		u := insertUser(t, e.pool, "")
		id := setup(u)
		e.expect(0, u, cityAt, true)
		e.remove(u, id)
		if !e.stored(u, cityAt) {
			t.Errorf("%s: the snapshot went with the removed city", name)
		}
		e.expect(0, u, cityAt, true)
	}
}

// hold locks the rows q selects in a transaction of the test's own, so that
// whoever needs them next stops there until release.
func (e guardEnv) hold(q string, args ...any) (release func()) {
	e.t.Helper()
	tx, err := e.pool.BeginTx(e.ctx, pgx.TxOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	tag, err := tx.Exec(e.ctx, q, args...)
	if err != nil || tag.RowsAffected() == 0 {
		e.t.Fatalf("hold %q: %v rows %v", q, tag.RowsAffected(), err)
	}
	return func() {
		if err := tx.Commit(e.ctx); err != nil {
			e.t.Fatal(err)
		}
	}
}

// waiting blocks until n statements in this database are waiting on a lock.
func (e guardEnv) waiting(n int) {
	e.t.Helper()
	for {
		var got int
		if err := e.pool.QueryRow(e.ctx, `
SELECT count(*) FROM pg_stat_activity
WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&got); err != nil {
			e.t.Fatalf("waiting for %d blocked statements: %v", n, err)
		}
		if got >= n {
			return
		}
		select {
		case <-e.ctx.Done():
			e.t.Fatalf("%d statements blocked, want %d", got, n)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

type outcome struct {
	ok  bool
	err error
}

func async(f func() (bool, error)) <-chan outcome {
	ch := make(chan outcome, 1)
	go func() {
		ok, err := f()
		ch <- outcome{ok, err}
	}()
	return ch
}

// The delete is under way and uncommitted: it is stopped on the city's row,
// after taking the person's lock. The write must wait for it and then find the
// city gone.
func TestSnapshotWriteWaitsForAnUncommittedDelete(t *testing.T) {
	for w := range writers {
		t.Run(writers[w].name, func(t *testing.T) {
			e := newGuardEnv(t)
			u := insertUser(t, e.pool, "")
			e.home(u, homeAt)
			id := e.city(u, cityAt)

			release := e.hold(`SELECT 1 FROM user_cities WHERE id = $1 FOR UPDATE`, id)
			del := async(func() (bool, error) { return DeleteUserCity(e.ctx, e.pool, u, id, guardKey) })
			e.waiting(1)
			write := async(func() (bool, error) { return writers[w].write(e, u, cityAt) })
			e.waiting(2)
			release()

			if r := <-del; r.err != nil || !r.ok {
				t.Fatalf("delete: %+v", r)
			}
			if r := <-write; r.err != nil || r.ok {
				t.Errorf("write = %+v, want it skipped", r)
			}
			if e.stored(u, cityAt) {
				t.Errorf("the removed city has a snapshot")
			}
		})
	}
}

// The write is under way and uncommitted: it is stopped on the snapshot's row,
// after taking the person's lock. The delete must wait for it and then remove
// what it wrote.
func TestDeleteWaitsForAnUncommittedSnapshotWrite(t *testing.T) {
	for w := range writers {
		t.Run(writers[w].name, func(t *testing.T) {
			e := newGuardEnv(t)
			u := insertUser(t, e.pool, "")
			e.home(u, homeAt)
			id := e.city(u, cityAt)
			e.expect(0, u, cityAt, true)

			release := e.hold(`SELECT 1 FROM user_concert_snapshots WHERE user_id = $1 FOR UPDATE`, u)
			write := async(func() (bool, error) { return writers[w].write(e, u, cityAt) })
			e.waiting(1)
			del := async(func() (bool, error) { return DeleteUserCity(e.ctx, e.pool, u, id, guardKey) })
			e.waiting(2)
			release()

			if r := <-write; r.err != nil || !r.ok {
				t.Errorf("write = %+v, want it written", r)
			}
			if r := <-del; r.err != nil || !r.ok {
				t.Fatalf("delete: %+v", r)
			}
			if e.stored(u, cityAt) {
				t.Errorf("the removed city has a snapshot")
			}
		})
	}
}
