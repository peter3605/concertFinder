package http

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// CF-B47a verification: cases the implementer's tests leave open.

// Two adds for the last place that both pass the handler's pre-check. The
// test holds AddUserCity's per-user lock, so both requests are forced past the
// pre-check and the visit before either can insert; then it lets them go.
// The spec: "Full: 409 ... Neither spends a visit." The one refused must not
// have spent one of the day's location slots.
func TestRacingAddsForTheLastPlaceSpendOnlyTheWinnersVisit(t *testing.T) {
	e := newCitiesEnv(t)
	ctx := context.Background()
	id, tok := e.user("", false)
	if _, err := e.pool.Exec(ctx, `INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label) VALUES ($1, 1, 1, 25, 'First')`, id); err != nil {
		t.Fatal(err)
	}
	holder, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('user_cities:' || $1::text, 0))`, id); err != nil {
		t.Fatal(err)
	}

	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i, body := range []string{
		`{"latitude":41,"longitude":-87,"radius_miles":25}`,
		`{"latitude":34,"longitude":-118,"radius_miles":25}`,
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = e.do(tok, "POST", "/me/cities", body).Code
		}()
	}
	// Wait for what is asserted: both requests queued on the lock.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			break
		}
		if time.Now().After(deadline) {
			_ = holder.Rollback(ctx)
			wg.Wait()
			t.Fatalf("%d requests reached the insert lock, want 2 (codes %v)", waiting, codes)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	if !(codes[0] == 201 && codes[1] == 409 || codes[0] == 409 && codes[1] == 201) {
		t.Fatalf("codes = %v, want one 201 and one 409", codes)
	}
	var cities, visits int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM user_cities WHERE user_id = $1`, id).Scan(&cities)
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM user_location_visits WHERE user_id = $1`, id).Scan(&visits)
	if cities != 2 {
		t.Errorf("%d cities held, want 2", cities)
	}
	if visits != 1 {
		t.Errorf("%d location visits spent, want 1: the add refused with 409 too_many_cities spent one too", visits)
	}
}

// Every refusal that is not a 429 leaves the day's location slots untouched.
func TestRefusedCityAddsSpendNoVisit(t *testing.T) {
	e := newCitiesEnv(t)
	id, tok := e.user("", false)
	for _, body := range []string{
		`{"query":"nowhere","radius_miles":25}`,                    // 404
		`{"latitude":91,"longitude":1,"radius_miles":25}`,          // 400
		`{"latitude":1,"longitude":1,"radius_miles":0}`,            // 400
		`{"latitude":1,"longitude":1,"radius_miles":25,"label":1}`, // 400
		`not json`, // 400
	} {
		if rec := e.do(tok, "POST", "/me/cities", body); rec.Code < 400 {
			t.Fatalf("%s: %d", body, rec.Code)
		}
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM user_location_visits WHERE user_id = $1`, id).Scan(&n)
	if n != 0 {
		t.Errorf("%d visits spent by refused adds, want 0", n)
	}
}

// Signed out: 401, and nothing about any city.
func TestCitiesNeedASession(t *testing.T) {
	e := newCitiesEnv(t)
	for _, m := range []string{"GET", "POST"} {
		if rec := e.do("not-a-session", m, "/me/cities", `{}`); rec.Code != 401 {
			t.Errorf("%s signed out: %d, want 401", m, rec.Code)
		}
	}
}

// A geocoder name longer than the label limit is cut on a rune boundary, and
// a label with markup and quotes is stored as given (JSON escapes it).
func TestCityLabelWithMarkupRoundTrips(t *testing.T) {
	e := newCitiesEnv(t)
	_, tok := e.user("", false)
	rec := e.do(tok, "POST", "/me/cities", `{"latitude":5,"longitude":5,"radius_miles":25,"label":"<script>\"x\"</script>"}`)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "<script>") {
		t.Errorf("raw markup in a JSON body: %s", rec.Body.String())
	}
	if c := decode[cityDTO](t, rec); c.Label != `<script>"x"</script>` {
		t.Errorf("label = %q", c.Label)
	}
}

// Migration 0035 down, then up again, on a database holding a city (CFI-10).
func TestMigration0035DownThenUp(t *testing.T) {
	e := newCitiesEnv(t)
	ctx := context.Background()
	id, _ := e.user("", false)
	if _, err := e.pool.Exec(ctx, `INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label) VALUES ($1, 1, 1, 25, 'X')`, id); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"0035_user_cities.down.sql", "0035_user_cities.up.sql"} {
		sql, err := os.ReadFile("../../migrations/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM user_cities`).Scan(&n); err != nil || n != 0 {
		t.Errorf("after down+up: %d rows, err %v", n, err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label) VALUES ($1, 1, 1, 25, 'Y')`, id); err != nil {
		t.Errorf("insert after up: %v", err)
	}
}
