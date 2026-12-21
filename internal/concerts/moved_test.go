package concerts

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/testdb"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// Moved shows (CF-B43): the venue day is half of the dedup key, so a show
// Ticketmaster moves is a new row; these tests drive the real upsert, move and
// save queries against a database of their own.

var (
	t0 = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	t1 = t0.Add(time.Hour)
	t2 = t0.Add(2 * time.Hour)
	t3 = t0.Add(3 * time.Hour)
)

type movedEnv struct {
	t    *testing.T
	pool *pgxpool.Pool
	ctx  context.Context
}

func newMovedEnv(t *testing.T) *movedEnv {
	return &movedEnv{t: t, pool: testdb.Isolated(t, "../../migrations"), ctx: context.Background()}
}

func (e *movedEnv) user() uuid.UUID {
	e.t.Helper()
	id := uuid.New()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce)
		VALUES ($1, $2, 'T', '\x00', '\x00')`, id, "sp-"+id.String()); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// show builds one stored show for artist on venue-day day, merged from one
// listing per id, as a scan would.
func show(artist, day string, status string, asOf time.Time, ids ...string) Concert {
	m := NewMerger()
	for _, id := range ids {
		m.Add(tmEventToConcert(ticketmaster.Event{
			ID: id, Name: artist, URL: "https://tm.example/x",
			Start:     time.Date(2027, 3, 1, 3, 0, 0, 0, time.UTC),
			LocalDate: day,
			Venue:     ticketmaster.Venue{Name: "The Room", City: "Portland"},
			Status:    status, StatusKnown: true, AsOf: asOf,
		}, Target{ID: "tgt", Name: artist}))
	}
	return m.All()[0]
}

// store writes a scan's rows the way the scan worker does.
func (e *movedEnv) store(cs ...Concert) {
	e.t.Helper()
	rows := make([]db.ConcertRow, len(cs))
	for i, c := range cs {
		row, err := RowOf(c, t3)
		if err != nil {
			e.t.Fatal(err)
		}
		rows[i] = row
	}
	if err := db.UpsertConcerts(e.ctx, e.pool, rows); err != nil {
		e.t.Fatal(err)
	}
	ApplyMoves(e.ctx, e.pool, rows)
}

func (e *movedEnv) save(u uuid.UUID, c Concert) {
	e.t.Helper()
	if ok, err := db.SaveConcert(e.ctx, e.pool, u, c.DedupKey, 100); err != nil || !ok {
		e.t.Fatalf("save: %v %v", ok, err)
	}
}

// saves returns the person's saved keys with their moved_from.
func (e *movedEnv) saves(u uuid.UUID) map[string]string {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT dedup_key, COALESCE(moved_from, '') FROM user_saved_concerts WHERE user_id = $1`, u)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, mf string
		if err := rows.Scan(&k, &mf); err != nil {
			e.t.Fatal(err)
		}
		out[k] = mf
	}
	return out
}

type storedRow struct {
	status, supersededBy string
	changed, asOf        *time.Time
	ids                  []string
	body                 string
}

func (e *movedEnv) row(c Concert) storedRow {
	e.t.Helper()
	var r storedRow
	var st, sup *string
	if err := e.pool.QueryRow(e.ctx, `SELECT status, superseded_by, status_changed_at, as_of, tm_event_ids, data::text FROM concerts WHERE dedup_key = $1`, c.DedupKey).
		Scan(&st, &sup, &r.changed, &r.asOf, &r.ids, &r.body); err != nil {
		e.t.Fatalf("read row: %v", err)
	}
	if st != nil {
		r.status = *st
	}
	if sup != nil {
		r.supersededBy = *sup
	}
	return r
}

func uid(prefix string) string { return prefix + uuid.NewString()[:8] }

func TestUpsertNeverLetsAnOlderAnswerOverwriteANewerRow(t *testing.T) {
	e := newMovedEnv(t)
	id := uid("EV")

	e.store(show("Older", "2027-03-04", StatusCanceled, t2, id))
	row := e.show1("Older", "2027-03-04")
	if got := e.row(row); got.status != StatusCanceled || got.changed == nil || got.asOf == nil || !got.asOf.Equal(t2) {
		t.Fatalf("after the first write: %+v", got)
	}
	firstChange := *e.row(row).changed

	// A cached listing from before the cancellation arrives from another scan.
	e.store(show("Older", "2027-03-04", "", t1, id))
	got := e.row(row)
	if got.status != StatusCanceled {
		t.Errorf("an older normal listing un-canceled the show: status %q", got.status)
	}
	if !contains(got.body, `"status": "canceled"`) {
		t.Errorf("an older listing overwrote the stored body: %s", got.body)
	}
	if !got.asOf.Equal(t2) {
		t.Errorf("as_of moved backwards to %v", got.asOf)
	}

	// A newer answer does apply, and going back to normal keeps the time the
	// status last changed to something.
	e.store(show("Older", "2027-03-04", "", t3, id))
	got = e.row(row)
	if got.status != "" || contains(got.body, "status") {
		t.Errorf("a newer normal listing did not restore the show: %+v", got)
	}
	if got.changed == nil || !got.changed.Equal(firstChange) {
		t.Errorf("status_changed_at = %v after returning to normal, want the earlier %v", got.changed, firstChange)
	}
}

func contains(s, sub string) bool { return len(sub) > 0 && indexOf(s, sub) >= 0 }
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// show1 is the concert a scan would have for this artist and day, for reading
// its row back.
func (e *movedEnv) show1(artist, day string) Concert {
	return show(artist, day, "", t0, "unused")
}

func TestUpsertStatusChangedAtMovesOnlyWhenAStatusAppears(t *testing.T) {
	e := newMovedEnv(t)
	id := uid("EV")
	c := show("Stamp", "2027-03-04", "", t1, id)
	e.store(c)
	if got := e.row(c); got.changed != nil || got.status != "" {
		t.Fatalf("a normal insert set a status or a change time: %+v", got)
	}
	e.store(show("Stamp", "2027-03-04", StatusPostponed, t2, id))
	postponedAt := e.row(c).changed
	if postponedAt == nil {
		t.Fatal("status_changed_at not set when the status became postponed")
	}
	e.store(show("Stamp", "2027-03-04", StatusPostponed, t3, id))
	if got := e.row(c).changed; got == nil || !got.Equal(*postponedAt) {
		t.Errorf("an unchanged status moved status_changed_at: %v -> %v", postponedAt, got)
	}
	e.store(show("Stamp", "2027-03-04", StatusCanceled, t3.Add(time.Minute), id))
	if got := e.row(c).changed; got == nil || !got.After(*postponedAt) {
		t.Errorf("postponed then canceled did not renew status_changed_at: %v", got)
	}
	// Inserting a row that is canceled from the start sets it too.
	d := show("Fresh", "2027-03-04", StatusCanceled, t1, uid("EV"))
	e.store(d)
	if got := e.row(d); got.status != StatusCanceled || got.changed == nil {
		t.Errorf("a canceled insert: %+v", got)
	}
}

// A row with no as_of is the oldest answer there is: anything dated overwrites
// it. This is what rows written before the column existed look like.
func TestUpsertOverwritesARowWithNoAsOf(t *testing.T) {
	e := newMovedEnv(t)
	c := show("Legacy", "2027-03-04", StatusCanceled, t1, uid("EV"))
	e.store(c)
	if _, err := e.pool.Exec(e.ctx, `UPDATE concerts SET as_of = NULL, status = NULL, tm_event_ids = '{}' WHERE dedup_key = $1`, c.DedupKey); err != nil {
		t.Fatal(err)
	}
	e.store(show("Legacy", "2027-03-04", StatusPostponed, t0, c.EventIDs...))
	if got := e.row(c); got.status != StatusPostponed || got.asOf == nil {
		t.Errorf("a row without as_of was not overwritten: %+v", got)
	}
}

func TestMovedShowMovesEachPersonsSave(t *testing.T) {
	e := newMovedEnv(t)
	festival := uid("EV")

	oldDay := show("Mover", "2027-03-04", "", t1, festival)
	e.store(oldDay)

	alice, bob, carol := e.user(), e.user(), e.user()
	// Alice saved it with an artist ref and a snapshot older than the move.
	e.save(alice, oldDay)
	if _, err := e.pool.Exec(e.ctx, `UPDATE user_saved_concerts SET artist_ref = '{"id":"alice-ref"}', saved_at = '2026-11-01T00:00:00Z' WHERE user_id = $1`, alice); err != nil {
		t.Fatal(err)
	}
	// Bob saved a different show of someone else; it must not move.
	other := show("Someone Else", "2027-03-04", "", t1, uid("EV"))
	e.store(other)
	e.save(bob, other)
	// Carol saved both dates already.
	newDay := show("Mover", "2027-03-20", StatusRescheduled, t2, festival)
	e.store(newDay) // stores the new date; this is the first scan that sees it
	// Re-create the situation for Carol: she saved the old date before the move
	// and the new one by hand. Put her old save back as if made before it.
	e.pool.Exec(e.ctx, `UPDATE concerts SET superseded_by = NULL WHERE dedup_key = $1`, oldDay.DedupKey)
	e.save(carol, oldDay)
	e.save(carol, newDay)

	// Replay the move with the stored rows as they stand.
	row, _ := RowOf(newDay, t3)
	ApplyMoves(e.ctx, e.pool, []db.ConcertRow{row})

	a := e.saves(alice)
	if len(a) != 1 || a[newDay.DedupKey] != "2027-03-04" {
		t.Errorf("alice's saves = %v, want one on the new date moved from 2027-03-04", a)
	}
	var savedAt time.Time
	var ref string
	if err := e.pool.QueryRow(e.ctx, `SELECT saved_at, artist_ref::text FROM user_saved_concerts WHERE user_id = $1`, alice).Scan(&savedAt, &ref); err != nil {
		t.Fatal(err)
	}
	if savedAt.UTC().Year() != 2026 || savedAt.UTC().Month() != 10 && savedAt.UTC().Month() != 11 || !contains(ref, "alice-ref") {
		t.Errorf("the moved save lost saved_at or artist_ref: %v %s", savedAt, ref)
	}
	if b := e.saves(bob); len(b) != 1 || b[other.DedupKey] != "" {
		t.Errorf("bob's save of another show was touched: %v", b)
	}
	c := e.saves(carol)
	if len(c) != 1 || c[newDay.DedupKey] != "2027-03-04" {
		t.Errorf("carol, who had both dates saved, has %v; want one save on the new date, moved_from 2027-03-04", c)
	}
	if got := e.row(oldDay).supersededBy; got != newDay.DedupKey {
		t.Errorf("old row superseded_by = %q, want the new key", got)
	}
}

func TestMovedShowIsNotMovedBackByAnOlderListing(t *testing.T) {
	e := newMovedEnv(t)
	id := uid("EV")
	oldDay := show("Sticky", "2027-03-04", "", t1, id)
	e.store(oldDay)
	u := e.user()
	e.save(u, oldDay)
	newDay := show("Sticky", "2027-03-20", "", t2, id)
	e.store(newDay)
	if got := e.saves(u); got[newDay.DedupKey] == "" {
		t.Fatalf("save did not move: %v", got)
	}

	// A cached listing of the old date, older than the one that moved it.
	e.store(show("Sticky", "2027-03-04", "", t1.Add(30*time.Minute), id))
	if got := e.row(oldDay).supersededBy; got != newDay.DedupKey {
		t.Errorf("an older listing of the old date moved the show back: superseded_by %q", got)
	}
	if got := e.saves(u); len(got) != 1 || got[newDay.DedupKey] == "" {
		t.Errorf("saves after the older listing: %v", got)
	}
	// The same listing seen again changes nothing either.
	e.store(newDay)
	if got := e.saves(u); len(got) != 1 {
		t.Errorf("saves after the new date was stored again: %v", got)
	}
	// A listing of the old date newer than the move does bring it back.
	e.store(show("Sticky", "2027-03-04", "", t3.Add(time.Hour), id))
	if got := e.row(oldDay).supersededBy; got != "" {
		t.Errorf("a newer listing of the old date left it superseded: %q", got)
	}
}

func TestMoveNeverMixesArtistsOrPartialIDs(t *testing.T) {
	e := newMovedEnv(t)

	t.Run("two artists on one festival ID", func(t *testing.T) {
		fest := uid("FEST")
		a := show("Artist One", "2027-06-01", "", t1, fest)
		b := show("Artist Two", "2027-06-01", "", t1, fest)
		e.store(a, b)
		ua, ub := e.user(), e.user()
		e.save(ua, a)
		e.save(ub, b)
		// The festival moves; only artist one's new row is stored so far.
		a2 := show("Artist One", "2027-06-08", "", t2, fest)
		e.store(a2)
		if got := e.saves(ua); got[a2.DedupKey] == "" {
			t.Errorf("artist one's save did not follow: %v", got)
		}
		if got := e.saves(ub); len(got) != 1 || got[b.DedupKey] != "" {
			t.Errorf("artist two's save moved with artist one's: %v", got)
		}
		if e.row(b).supersededBy != "" {
			t.Error("artist two's row was replaced by artist one's")
		}
	})

	t.Run("a partial ID match", func(t *testing.T) {
		x1, x2 := uid("A"), uid("B")
		merged := show("Partial", "2027-07-01", "", t1, x1, x2) // two listings merged
		e.store(merged)
		u := e.user()
		e.save(u, merged)
		e.store(show("Partial", "2027-07-09", "", t2, x1)) // only one of the two
		if got := e.saves(u); len(got) != 1 || got[merged.DedupKey] != "" {
			t.Errorf("a partial ID match moved the save: %v", got)
		}
		// Covering every ID does.
		full := show("Partial", "2027-07-09", "", t2, x1, x2, uid("C"))
		e.store(full)
		if got := e.saves(u); got[full.DedupKey] != "2027-07-01" {
			t.Errorf("a superset of IDs did not move the save: %v", got)
		}
	})

	t.Run("a row with no ID is never part of a move", func(t *testing.T) {
		old := show("NoID", "2027-08-01", "", t1, uid("EV"))
		e.store(old)
		u := e.user()
		e.save(u, old)
		fb := Concert{Artist: ArtistRef{Name: "NoID"}, Date: time.Date(2027, 8, 9, 3, 0, 0, 0, time.UTC), LocalDate: "2027-08-09", Venue: "The Room", City: "Portland"}
		fb.DedupKey = DedupKey(fb.Artist.Name, fb.LocalDay(), fb.Venue, fb.City)
		e.store(fb)
		if got := e.row(fb); len(got.ids) != 0 {
			t.Errorf("ids = %v", got.ids)
		}
		if got := e.saves(u); len(got) != 1 || got[old.DedupKey] != "" {
			t.Errorf("a listing with no ID moved a save: %v", got)
		}
	})

	t.Run("an answer that is not newer does not move it", func(t *testing.T) {
		id := uid("EV")
		old := show("Stale", "2027-09-01", "", t2, id)
		e.store(old)
		u := e.user()
		e.save(u, old)
		e.store(show("Stale", "2027-09-09", "", t1, id)) // older answer
		if got := e.saves(u); len(got) != 1 || got[old.DedupKey] != "" {
			t.Errorf("an older answer moved the save: %v", got)
		}
	})
}

func TestSavingOrUnsavingAReplacedKeyActsOnTheRowItBecame(t *testing.T) {
	e := newMovedEnv(t)
	id := uid("EV")
	oldDay := show("Alias", "2027-03-04", "", t1, id)
	newDay := show("Alias", "2027-03-20", "", t2, id)
	e.store(oldDay)
	e.store(newDay)
	u := e.user()

	e.save(u, oldDay) // a stale client saves the old key
	if got := e.saves(u); len(got) != 1 || got[newDay.DedupKey] != "" {
		t.Errorf("saving the replaced key saved %v, want the new show", got)
	}
	if err := db.UnsaveConcert(e.ctx, e.pool, u, oldDay.DedupKey); err != nil {
		t.Fatal(err)
	}
	if got := e.saves(u); len(got) != 0 {
		t.Errorf("unsaving the replaced key left %v", got)
	}
	// A key nothing replaced is untouched by the resolution.
	plain := show("Plain", "2027-04-04", "", t1, uid("EV"))
	e.store(plain)
	e.save(u, plain)
	if got := e.saves(u); len(got) != 1 || got[plain.DedupKey] != "" {
		t.Errorf("a plain save = %v", got)
	}
}
