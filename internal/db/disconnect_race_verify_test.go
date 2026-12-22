package db_test

import (
	"context"
	"testing"
	"time"

	. "github.com/peterho/concertfinder/internal/db"
)

// The account's first profile save is under way, so the disconnect finds no
// committed row to delete: only the person's lock makes it wait and then remove
// what was saved (CF-B50).
func TestDisconnectWaitsForAnUncommittedFirstProfile(t *testing.T) {
	e := newGuardEnv(t)
	u := e.spotifyUser()
	tx, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(e.ctx) }()
	if _, err := tx.Exec(e.ctx, `INSERT INTO affinity_profiles (user_id, artists, computed_at) VALUES ($1, '[]', now())`, u); err != nil {
		t.Fatal(err)
	}
	save := async(func() (bool, error) { return SaveAffinityProfile(e.ctx, e.pool, u, []byte(`[]`)) })
	e.waiting(1)
	del := async(func() (bool, error) { return true, DisconnectSpotify(e.ctx, e.pool, u) })
	e.waiting(2)
	if err := tx.Rollback(e.ctx); err != nil {
		t.Fatal(err)
	}
	if r := <-save; r.err != nil || !r.ok {
		t.Errorf("save = %+v, want it written", r)
	}
	if r := <-del; r.err != nil {
		t.Fatalf("disconnect: %v", r.err)
	}
	if _, _, ok, err := LoadFreshAffinityProfile(e.ctx, e.pool, u, time.Hour); err != nil || ok {
		t.Errorf("a disconnected account has a profile (%v)", err)
	}
}

// One person's disconnect neither blocks nor refuses another's writes, and
// leaves what they stored alone (CFI-5).
func TestDisconnectDoesNotTouchAnotherPerson(t *testing.T) {
	e := newGuardEnv(t)
	leaving, other := e.spotifyUser(), e.spotifyUser()
	del, release := e.uncommittedDisconnect(leaving)

	short, cancel := context.WithTimeout(e.ctx, 5*time.Second)
	defer cancel()
	o := guardEnv{t: t, ctx: short, pool: e.pool}
	for _, w := range profileWriters {
		if ok, err := w.write(o, other); err != nil || !ok {
			t.Errorf("%s for the other person: %v %v, want written", w.name, ok, err)
		}
	}
	if ok, err := SaveAffinityProfile(short, e.pool, other, []byte(`[]`)); err != nil || !ok {
		t.Errorf("profile for the other person: %v %v, want written", ok, err)
	}
	release()
	if r := <-del; r.err != nil {
		t.Fatalf("disconnect: %v", r.err)
	}
	if !e.stored(other, homeAt) {
		t.Error("the other person's show list is gone")
	}
	if _, _, ok, err := LoadFreshAffinityProfile(e.ctx, e.pool, other, time.Hour); err != nil || !ok {
		t.Errorf("the other person's profile is gone (%v)", err)
	}
}
