package db_test

import (
	"context"
	"testing"
	"time"

	. "github.com/peterho/concertfinder/internal/db"
)

// While a snapshot write holds the person's lock, rows that refer to the person
// can still be inserted: a plain FOR UPDATE would stall quota charges, saves and
// sessions behind every scan (CF-B49).
func TestSnapshotWriteDoesNotBlockRowsThatReferToThePerson(t *testing.T) {
	e := newGuardEnv(t)
	u := insertUser(t, e.pool, "")
	e.home(u, homeAt)
	e.expect(0, u, homeAt, true)

	release := e.hold(`SELECT 1 FROM user_concert_snapshots WHERE user_id = $1 FOR UPDATE`, u)
	write := async(func() (bool, error) { return writers[0].write(e, u, homeAt) })
	e.waiting(1)
	ctx, cancel := context.WithTimeout(e.ctx, 5*time.Second)
	defer cancel()
	if _, err := e.pool.Exec(ctx, `INSERT INTO rate_ledger (user_id, source, day, count) VALUES ($1, 'ticketmaster', CURRENT_DATE, 1)`, u); err != nil {
		t.Errorf("an insert referring to the person was blocked: %v", err)
	}
	release()
	if r := <-write; r.err != nil || !r.ok {
		t.Errorf("write = %+v, want it written", r)
	}
}

// One person cannot delete another's city, and a failed attempt leaves the
// owner's show list alone (CFI-5).
func TestDeletingAnotherPersonsCityLeavesTheirSnapshot(t *testing.T) {
	e := newGuardEnv(t)
	owner, stranger := insertUser(t, e.pool, ""), insertUser(t, e.pool, "")
	id := e.city(owner, cityAt)
	e.expect(0, owner, cityAt, true)
	if ok, err := DeleteUserCity(e.ctx, e.pool, stranger, id, guardKey); err != nil || ok {
		t.Errorf("delete by a stranger = %v %v, want false", ok, err)
	}
	if !e.stored(owner, cityAt) {
		t.Error("the owner's snapshot is gone")
	}
	e.expect(0, owner, cityAt, true)
}

// The city's first scan is saving, uncommitted, when the city is removed. There
// is no committed snapshot row for the delete to find or wait on, so only the
// person's lock can make it wait and then remove what the scan wrote.
func TestDeleteWaitsForAnUncommittedFirstSnapshot(t *testing.T) {
	for w := range writers {
		t.Run(writers[w].name, func(t *testing.T) {
			e := newGuardEnv(t)
			u := insertUser(t, e.pool, "")
			e.home(u, homeAt)
			id := e.city(u, cityAt)

			// An uncommitted row with the same key stops the write on the unique
			// index, after it has taken the lock and checked the place. Rolled
			// back, it lets the write insert its own.
			tx, err := e.pool.Begin(e.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			if _, err := tx.Exec(e.ctx, `
INSERT INTO user_concert_snapshots (user_id, location_key, dedup_keys, computed_at) VALUES ($1, $2, '{}', now())`, u, cityAt.key()); err != nil {
				t.Fatal(err)
			}
			write := async(func() (bool, error) { return writers[w].write(e, u, cityAt) })
			e.waiting(1)
			del := async(func() (bool, error) { return DeleteUserCity(e.ctx, e.pool, u, id, guardKey) })
			select {
			case r := <-del:
				t.Errorf("delete = %+v before the write committed, want it to wait", r)
				del = nil
			case <-time.After(300 * time.Millisecond):
				e.waiting(2)
			}
			if err := tx.Rollback(e.ctx); err != nil {
				t.Fatal(err)
			}
			if r := <-write; r.err != nil || !r.ok {
				t.Errorf("write = %+v, want it written", r)
			}
			if del != nil {
				if r := <-del; r.err != nil || !r.ok {
					t.Fatalf("delete: %+v", r)
				}
			}
			if e.stored(u, cityAt) {
				t.Error("the removed city has a snapshot")
			}
		})
	}
}
