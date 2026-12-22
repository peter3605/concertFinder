package jobs

import (
	"context"
	"testing"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
)

// docs/specs/pick-alerts.md, Scan: "A failure to read or write either table
// announces nothing for that scan". TestAlertKnownTableErrorAnnouncesNothing
// covers the known table going away; these cover the other failures, each on
// a scan that would otherwise announce a show.
func TestAlertAnyTableFailureAnnouncesNothing(t *testing.T) {
	const refuse = `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused by test'; END $$;`
	for _, tc := range []struct{ name, sql string }{
		{"writing known", refuse + `CREATE TRIGGER refuse BEFORE INSERT ON user_alert_known FOR EACH ROW EXECUTE FUNCTION refuse()`},
		{"reading baselines", `ALTER TABLE user_alert_baselines RENAME TO elsewhere`},
		{"writing baselines", refuse + `CREATE TRIGGER refuse BEFORE INSERT ON user_alert_baselines FOR EACH ROW EXECUTE FUNCTION refuse()`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAlertEnv(t, true, true)
			e.bell("A")
			e.scan(alertLoc, nil, true, "tm:A") // A is baselined
			e.bell("B")                         // B is not, so this scan notes and baselines it
			if _, err := e.pool.Exec(context.Background(), tc.sql); err != nil {
				t.Fatal(err)
			}
			f := e.scan(alertLoc, []concerts.Concert{show("A", future(1)), show("B", future(2))}, true, "tm:A", "tm:B")
			wantJobs(t, "email", f.email)
			wantJobs(t, "push", f.push)
		})
	}
}

// Nobody is contacted unasked (CFI-7), and what one person's scan notes says
// nothing about another's (CFI-5).
func TestAlertsAreOptInAndPerPerson(t *testing.T) {
	e := newAlertEnv(t, false, false)
	e.bell("A")
	e.scan(alertLoc, nil, true, "tm:A")
	s := show("A", future(1))
	f := e.scan(alertLoc, []concerts.Concert{s}, true, "tm:A") // noted for the first person
	wantJobs(t, "email with neither channel on", f.email)
	wantJobs(t, "push with neither channel on", f.push)

	second := &alertEnv{t: t, pool: e.pool, user: insertAlertUser(t, e)}
	second.bell("A")
	second.scan(alertLoc, nil, true, "tm:A")
	f = second.scan(alertLoc, []concerts.Concert{s}, true, "tm:A")
	wantJobs(t, "second person's email", f.email, s.DedupKey)
	wantJobs(t, "second person's push", f.push, s.DedupKey)
}

func insertAlertUser(t *testing.T, e *alertEnv) db.User {
	t.Helper()
	ctx := context.Background()
	var id = e.user.ID
	id[0] ^= 0xff
	if _, err := e.pool.Exec(ctx, `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce, email, instant_notify_opt_in, push_opt_in)
VALUES ($1, NULL, 'second', ''::bytea, ''::bytea, 'alerts-second@example.com', true, true)`, id); err != nil {
		t.Fatal(err)
	}
	u, err := db.GetUserByID(ctx, e.pool, id)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// Fix round 1: baselines are written before the jobs, but the jobs are decided
// from the baselines read at the start of the step. So in one scan a baselined
// artist is announced and a new one is only baselined; a failed write delays
// the alert to the next scan rather than losing it; and an incomplete scan
// still announces for an artist already baselined.
func TestAlertBaselineWriteOrderDelaysAndNeverLeaks(t *testing.T) {
	ctx := context.Background()
	e := newAlertEnv(t, true, true)
	e.bell("A")
	e.scan(alertLoc, nil, true, "tm:A")
	e.bell("B")
	a, b := show("A", future(1)), show("B", future(2))

	if _, err := e.pool.Exec(ctx, `
CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused by test'; END $$;
CREATE TRIGGER refuse BEFORE INSERT ON user_alert_baselines FOR EACH ROW EXECUTE FUNCTION refuse()`); err != nil {
		t.Fatal(err)
	}
	f := e.scan(alertLoc, []concerts.Concert{a, b}, true, "tm:A", "tm:B")
	wantJobs(t, "email while the write fails", f.email)
	if _, err := e.pool.Exec(ctx, `DROP TRIGGER refuse ON user_alert_baselines`); err != nil {
		t.Fatal(err)
	}

	// An incomplete scan writes no baseline, so B stays silent and A is announced.
	f = e.scan(alertLoc, []concerts.Concert{a, b}, false, "tm:A", "tm:B")
	wantJobs(t, "email from an incomplete scan", f.email, a.DedupKey)
	wantJobs(t, "push from an incomplete scan", f.push, a.DedupKey)
	if n := e.baselines(); n != 1 {
		t.Fatalf("baselines = %d, want 1 (A only)", n)
	}

	// The complete scan that baselines B must not announce even B's newest show.
	b2 := show("B", future(3))
	f = e.scan(alertLoc, []concerts.Concert{a, b, b2}, true, "tm:A", "tm:B")
	wantJobs(t, "email from the scan that baselines B", f.email, a.DedupKey) // A again: nothing here records it as sent
	if n := e.baselines(); n != 2 {
		t.Fatalf("baselines = %d, want 2", n)
	}
	b3 := show("B", future(4))
	f = e.scan(alertLoc, []concerts.Concert{b, b2, b3}, true, "tm:A", "tm:B")
	wantJobs(t, "email from the scan after", f.email, b3.DedupKey)
}
