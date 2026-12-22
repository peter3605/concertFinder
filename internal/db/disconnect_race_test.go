package db_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	. "github.com/peterho/concertfinder/internal/db"
)

// Once DisconnectSpotify commits, nothing Spotify-derived that it deleted is
// written back (CF-B50). The orders are forced by row locks held in a
// transaction of the test's own.

// spotifyUser is a person with a home and a Spotify connection. The credential
// is only bytes: nothing here decrypts it.
func (e guardEnv) spotifyUser() uuid.UUID {
	e.t.Helper()
	u := insertUser(e.t, e.pool, "")
	e.connect(u)
	e.home(u, homeAt)
	return u
}

func (e guardEnv) connect(u uuid.UUID) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, `UPDATE users SET encrypted_refresh_token = 'ct', refresh_token_nonce = 'nonce' WHERE id = $1`, u); err != nil {
		e.t.Fatal(err)
	}
}

func (e guardEnv) disconnect(u uuid.UUID) {
	e.t.Helper()
	if err := DisconnectSpotify(e.ctx, e.pool, u); err != nil {
		e.t.Fatal(err)
	}
}

// uncommittedDisconnect starts a disconnect that has taken the person's lock
// and is stopped on their session row. Call release to let it commit.
func (e guardEnv) uncommittedDisconnect(u uuid.UUID) (del <-chan outcome, release func()) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO sessions (id, user_id, expires_at) VALUES ($1, $2, now() + interval '1 day')`, uuid.NewString(), u); err != nil {
		e.t.Fatal(err)
	}
	release = e.hold(`SELECT 1 FROM sessions WHERE user_id = $1 FOR UPDATE`, u)
	del = async(func() (bool, error) { return true, DisconnectSpotify(e.ctx, e.pool, u) })
	e.waiting(1)
	return del, release
}

var profileWriters = []struct {
	name  string
	write func(e guardEnv, u uuid.UUID) (bool, error)
}{
	{"upsert", func(e guardEnv, u uuid.UUID) (bool, error) {
		return UpsertConcertSnapshot(e.ctx, e.pool, ConcertSnapshot{
			UserID: u, LocationKey: homeAt.key(), DedupKeys: []string{"show"}, ComputedAt: time.Now(), Complete: true,
		}, true, guardKey, fallbackAt.key())
	}},
	{"quota wait", func(e guardEnv, u uuid.UUID) (bool, error) {
		return MarkSnapshotQuotaWait(e.ctx, e.pool, u, homeAt.key(), time.Now().Add(time.Hour), true, guardKey, fallbackAt.key())
	}},
}

func TestSnapshotWriteWaitsForAnUncommittedDisconnect(t *testing.T) {
	for _, w := range profileWriters {
		t.Run(w.name, func(t *testing.T) {
			e := newGuardEnv(t)
			u := e.spotifyUser()
			del, release := e.uncommittedDisconnect(u)
			write := async(func() (bool, error) { return w.write(e, u) })
			e.waiting(2)
			release()

			if r := <-del; r.err != nil {
				t.Fatalf("disconnect: %v", r.err)
			}
			if r := <-write; r.err != nil || r.ok {
				t.Errorf("write = %+v, want it skipped", r)
			}
			if e.stored(u, homeAt) {
				t.Error("a disconnected account has a show list")
			}
		})
	}
}

// The account's first write is under way, so there is no committed row for the
// disconnect to find: only the person's lock makes it wait and then remove it.
func TestDisconnectWaitsForAnUncommittedFirstSnapshot(t *testing.T) {
	for _, w := range profileWriters {
		t.Run(w.name, func(t *testing.T) {
			e := newGuardEnv(t)
			u := e.spotifyUser()
			// An uncommitted row with the same key stops the write on the unique
			// index, after it has taken the lock. Rolled back, it lets the write
			// insert its own.
			tx, err := e.pool.Begin(e.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(e.ctx) }()
			if _, err := tx.Exec(e.ctx, `
INSERT INTO user_concert_snapshots (user_id, location_key, dedup_keys, computed_at) VALUES ($1, $2, '{}', now())`, u, homeAt.key()); err != nil {
				t.Fatal(err)
			}
			write := async(func() (bool, error) { return w.write(e, u) })
			e.waiting(1)
			del := async(func() (bool, error) { return true, DisconnectSpotify(e.ctx, e.pool, u) })
			e.waiting(2)
			if err := tx.Rollback(e.ctx); err != nil {
				t.Fatal(err)
			}
			if r := <-write; r.err != nil || !r.ok {
				t.Errorf("write = %+v, want it written", r)
			}
			if r := <-del; r.err != nil {
				t.Fatalf("disconnect: %v", r.err)
			}
			if e.stored(u, homeAt) {
				t.Error("a disconnected account has a show list")
			}
		})
	}
}

func TestProfileAndCredentialWritesWaitForAnUncommittedDisconnect(t *testing.T) {
	for name, write := range map[string]func(e guardEnv, u uuid.UUID) (bool, error){
		"profile": func(e guardEnv, u uuid.UUID) (bool, error) {
			return SaveAffinityProfile(e.ctx, e.pool, u, []byte(`[]`))
		},
		"rotated credential": func(e guardEnv, u uuid.UUID) (bool, error) {
			return UpdateRefreshToken(e.ctx, e.pool, u, []byte("new"), []byte("new-nonce"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newGuardEnv(t)
			u := e.spotifyUser()
			del, release := e.uncommittedDisconnect(u)
			wrote := async(func() (bool, error) { return write(e, u) })
			e.waiting(2)
			release()

			if r := <-del; r.err != nil {
				t.Fatalf("disconnect: %v", r.err)
			}
			if r := <-wrote; r.err != nil || r.ok {
				t.Errorf("write = %+v, want it skipped", r)
			}
			var profiles, credential int
			if err := e.pool.QueryRow(e.ctx, `
SELECT (SELECT count(*) FROM affinity_profiles WHERE user_id = $1),
       (SELECT length(encrypted_refresh_token) + length(refresh_token_nonce) FROM users WHERE id = $1)`, u).Scan(&profiles, &credential); err != nil {
				t.Fatal(err)
			}
			if profiles != 0 || credential != 0 {
				t.Errorf("profiles = %d, credential bytes = %d, want none", profiles, credential)
			}
		})
	}
}

// Only a list built with the profile needs a connection, and signing in again
// restores the writes.
func TestSnapshotWriteAfterADisconnect(t *testing.T) {
	e := newGuardEnv(t)
	u := e.spotifyUser()
	e.disconnect(u)
	for _, w := range profileWriters {
		if ok, err := w.write(e, u); err != nil || ok {
			t.Errorf("%s with the profile, disconnected: %v %v, want skipped", w.name, ok, err)
		}
	}
	for w := range writers { // no profile
		if ok, err := writers[w].write(e, u, homeAt); err != nil || !ok {
			t.Errorf("%s without the profile, disconnected: %v %v, want written", writers[w].name, ok, err)
		}
	}
	e.connect(u)
	for _, w := range profileWriters {
		if ok, err := w.write(e, u); err != nil || !ok {
			t.Errorf("%s with the profile, reconnected: %v %v, want written", w.name, ok, err)
		}
	}
	if ok, err := SaveAffinityProfile(e.ctx, e.pool, u, []byte(`[]`)); err != nil || !ok {
		t.Errorf("profile, reconnected: %v %v", ok, err)
	}
}
