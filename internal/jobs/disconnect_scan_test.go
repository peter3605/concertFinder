package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/affinity"
	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/spotify"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// A scan, refresh or digest under way when the account disconnects Spotify
// brings nothing Spotify-derived back (CF-B50).

// profileTM knows the profile artist "Profile Act" (P1) and the pick K1, each
// with one show.
type profileTM struct{ day string }

func (s profileTM) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(body string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	if strings.Contains(r.URL.Path, "attractions") {
		return reply(`{"_embedded":{"attractions":[{"id":"P1","name":"Profile Act"}]}}`)
	}
	id, name, venue := "K1", "Pick", "The Room"
	if r.URL.Query().Get("attractionId") == "P1" {
		id, name, venue = "P1", "Profile Act", "The Hall"
	}
	return reply(fmt.Sprintf(`{"page":{"totalPages":1},"_embedded":{"events":[{"id":"ev-%[1]s","name":"%[2]s live",
"url":"https://www.ticketmaster.com/event/%[1]s","dates":{"start":{"localDate":%[4]q,"localTime":"20:00:00"},"timezone":"America/New_York"},
"_embedded":{"venues":[{"name":%[3]q,"city":{"name":"New York"},"location":{"latitude":"40.71","longitude":"-74.01"}}],
"attractions":[{"id":"%[1]s","name":"%[2]s"}]}}]}}`, id, name, venue, s.day))
}

// hookWire runs hook once, before answering the first request whose URL holds
// match.
type hookWire struct {
	inner http.RoundTripper
	match string
	hook  func()
	once  sync.Once
}

func (h *hookWire) RoundTrip(r *http.Request) (*http.Response, error) {
	if h.hook != nil && strings.Contains(r.URL.String(), h.match) {
		h.once.Do(h.hook)
	}
	return h.inner.RoundTrip(r)
}

type disconnectEnv struct {
	*noticeEnv
	u    uuid.UUID
	loc  concerts.Location
	key  []byte
	wire *hookWire
	aff  *affinity.Service
}

const storedProfile = `[{"id":"sp1","name":"Profile Act","score":1,"signals":{"followed":true}}]`

// newDisconnectEnv is a connected account, opted into everything, with a home,
// a pick, a bell on the pick and one on the profile artist, and both artists
// baselined. With stored, the profile is already computed.
func newDisconnectEnv(t *testing.T, stored bool) *disconnectEnv {
	t.Helper()
	n := newNoticeEnv(t)
	e := &disconnectEnv{noticeEnv: n, key: make([]byte, 32), wire: &hookWire{inner: &spotifyQuotaWire{}, match: "api.spotify.com"}}
	e.u = insertAffinityQuotaUser(t, n.pool, e.key)
	e.exec(`UPDATE users SET email = 'd@example.test', digest_opt_in = true, instant_notify_opt_in = true, push_opt_in = true WHERE id = $1`, e.u)
	e.loc = e.home(e.u, 40.71, -74.01)
	e.exec(`INSERT INTO user_artist_picks (user_id, attraction_id, name) VALUES ($1, 'K1', 'Pick')`, e.u)
	for id, name := range map[string]string{"tm:K1": "Pick", "sp1": "Profile Act"} {
		if ok, err := db.SubscribeArtist(n.ctx, n.pool, e.u, id, name, 50); err != nil || !ok {
			t.Fatalf("subscribe: %v %v", ok, err)
		}
	}
	if stored {
		if ok, err := db.SaveAffinityProfile(n.ctx, n.pool, e.u, []byte(storedProfile)); err != nil || !ok {
			t.Fatalf("store profile: %v %v", ok, err)
		}
	}
	hc := &http.Client{Transport: e.wire}
	e.aff = &affinity.Service{
		Pool:    n.pool,
		Tokens:  &auth.TokenService{Pool: n.pool, EncKey: e.key, ClientID: "test", HTTPClient: hc},
		Spotify: spotify.NewClient(hc),
		TTL:     24 * time.Hour,
	}
	return e
}

func (e *disconnectEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *disconnectEnv) disconnect() {
	if err := db.DisconnectSpotify(e.ctx, e.pool, e.u); err != nil {
		e.t.Error(err)
	}
}

func (e *disconnectEnv) baseline() {
	e.t.Helper()
	if err := db.WriteAlertBaselines(e.ctx, e.pool, e.u, LocationKey(e.loc), []string{"tm:K1", "sp1"}, nil); err != nil {
		e.t.Fatal(err)
	}
}

// scan runs the real worker; during runs after the targets are built and
// before the search.
func (e *disconnectEnv) scan(during func(cancel context.CancelFunc)) error {
	e.t.Helper()
	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(e.pool), &river.Config{})
	if err != nil {
		e.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	tm := ticketmaster.NewClient(&http.Client{Transport: profileTM{day: future(1)}}, "test")
	w := &ScanConcertsWorker{
		Pool: e.pool, River: rc, Affinity: e.aff,
		Deps: func() concerts.SearchDeps {
			if during != nil {
				during(cancel)
			}
			return concerts.SearchDeps{Pool: e.pool, TM: tm, CacheTTL: time.Hour, Parallelism: 1}
		},
	}
	return w.Work(ctx, &river.Job[ScanConcertsArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   ScanConcertsArgs{UserID: e.u, Latitude: e.loc.Latitude, Longitude: e.loc.Longitude, RadiusMiles: e.loc.RadiusMiles},
	})
}

// refIDs is the artist IDs in the stored show list, sorted; nil with no list.
func (e *disconnectEnv) refIDs() []string {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `
SELECT r.value ->> 'id' FROM user_concert_snapshots s, jsonb_each(s.artist_refs) r
WHERE s.user_id = $1 ORDER BY 1`, e.u)
	if err != nil {
		e.t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		e.t.Fatal(err)
	}
	if len(ids) == 0 {
		return nil
	}
	return ids
}

func (e *disconnectEnv) count(q string) (n int) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.ctx, q).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *disconnectEnv) assertNothingLeft() {
	e.t.Helper()
	if e.hasSnapshot(e.u, e.loc) {
		e.t.Errorf("a disconnected account's scan wrote its show list: %v", e.refIDs())
	}
	if a, k := e.count(alertJobs), e.count(known); a != 0 || k != 0 {
		e.t.Errorf("alert jobs = %d, known = %d, want none", a, k)
	}
}

// digest runs the real digest worker and returns what it mailed.
func (e *disconnectEnv) digest(reasons ReasonSource) []string {
	e.t.Helper()
	mail := &capturingMail{}
	w := &SendDigestWorker{Pool: e.pool, Sender: mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }, Affinity: reasons}
	if err := w.Work(e.ctx, &river.Job[SendDigestArgs]{JobRow: &rivertype.JobRow{}, Args: SendDigestArgs{UserID: e.u}}); err != nil {
		e.t.Fatalf("digest: %v", err)
	}
	var out []string
	for _, m := range mail.msgs {
		out = append(out, fmt.Sprintf("%+v", m))
	}
	return out
}

// The control: connected, the same scan saves the profile artist, alerts, and
// its digest names them with the profile's reason line. So does an account
// that disconnected and signed in again.
func TestScanOfAConnectedAccountSavesAsBefore(t *testing.T) {
	for _, reconnected := range []bool{false, true} {
		e := newDisconnectEnv(t, false)
		if reconnected {
			e.disconnect()
			ct, nonce, err := auth.EncryptToken(e.key, []byte("again"))
			if err != nil {
				t.Fatal(err)
			}
			e.exec(`UPDATE users SET encrypted_refresh_token = $2, refresh_token_nonce = $3 WHERE id = $1`, e.u, ct, nonce)
		}
		if ok, err := db.SaveAffinityProfile(e.ctx, e.pool, e.u, []byte(storedProfile)); err != nil || !ok {
			t.Fatal(ok, err)
		}
		e.baseline()
		if err := e.scan(nil); err != nil {
			t.Fatal(err)
		}
		if got := e.refIDs(); !slices.Equal(got, []string{"sp1", "tm:K1"}) {
			t.Errorf("reconnected=%v: artist refs = %v", reconnected, got)
		}
		if n := e.count(alertJobs); n != 2 {
			t.Errorf("reconnected=%v: alert jobs = %d, want an email and a push", reconnected, n)
		}
		mail := e.digest(e.aff)
		if len(mail) != 1 || !strings.Contains(mail[0], "Profile Act") || !strings.Contains(mail[0], "You follow them") {
			t.Errorf("reconnected=%v: digest = %v", reconnected, mail)
		}
	}
}

func TestDisconnectMidScanLeavesNothingAndTheNextScanUsesPicks(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		for _, baselined := range []bool{false, true} {
			e := newDisconnectEnv(t, true)
			if baselined {
				e.baseline()
			}
			before := e.count(baselines)
			err := e.scan(func(cancel context.CancelFunc) {
				e.disconnect()
				if incomplete {
					cancel()
				}
			})
			if err != nil {
				t.Fatalf("incomplete=%v: Work = %v, want nil", incomplete, err)
			}
			e.assertNothingLeft()
			if n := e.count(baselines); n != before {
				t.Errorf("baselines = %d, was %d", n, before)
			}
			// The digest has nothing to send.
			if mail := e.digest(e.aff); len(mail) != 0 {
				t.Errorf("digest sent after the disconnect: %v", mail)
			}

			if err := e.scan(nil); err != nil {
				t.Fatalf("next scan: %v", err)
			}
			if got := e.refIDs(); !slices.Equal(got, []string{"tm:K1"}) {
				t.Errorf("artist refs after the rebuild = %v, want only tm:K1", got)
			}
			mail := e.digest(e.aff)
			if len(mail) != 1 {
				t.Fatalf("digest after the rebuild: %d mails, want 1", len(mail))
			}
			for _, s := range []string{"sp1", "Profile Act", "You follow them"} {
				if strings.Contains(mail[0], s) {
					t.Errorf("the digest after a disconnect holds %q", s)
				}
			}
		}
	}
}

// The scan is already running picks only when the disconnect lands: every
// profile artist is also a pick, so none went in, and it saves.
func TestScanThatUsedNoProfileArtistSavesThroughADisconnect(t *testing.T) {
	e := newDisconnectEnv(t, false)
	if ok, err := db.SaveAffinityProfile(e.ctx, e.pool, e.u, []byte(`[{"id":"sp2","name":"Pick","score":1}]`)); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := e.scan(func(context.CancelFunc) { e.disconnect() }); err != nil {
		t.Fatal(err)
	}
	if got := e.refIDs(); !slices.Equal(got, []string{"tm:K1"}) {
		t.Errorf("artist refs = %v, want tm:K1", got)
	}
}

// Disconnected while the profile was being computed: it is not stored, and the
// scan carries on with the picks and saves them.
func TestDisconnectWhileTheProfileIsComputed(t *testing.T) {
	e := newDisconnectEnv(t, false)
	e.wire.hook = e.disconnect
	if err := e.scan(nil); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM affinity_profiles`); n != 0 {
		t.Errorf("the deleted profile came back")
	}
	if got := e.refIDs(); !slices.Equal(got, []string{"tm:K1"}) {
		t.Errorf("artist refs = %v, want tm:K1", got)
	}
}

func TestRefreshEndsQuietlyWhenDisconnectedMidCompute(t *testing.T) {
	e := newDisconnectEnv(t, false)
	e.wire.hook = e.disconnect
	w := &RefreshAffinityWorker{Pool: e.pool, Affinity: e.aff}
	err := w.Work(e.ctx, &river.Job[RefreshAffinityArgs]{JobRow: &rivertype.JobRow{}, Args: RefreshAffinityArgs{UserID: e.u}})
	if err != nil {
		t.Errorf("Work = %v, want nil", err)
	}
	if n := e.count(`SELECT count(*) FROM affinity_profiles`); n != 0 {
		t.Errorf("the deleted profile came back")
	}
}

func TestQuotaWaitForADisconnectedAccountWritesNothing(t *testing.T) {
	e := newDisconnectEnv(t, false)
	e.wire.inner = &spotifyQuotaWire{quotaPaths: []string{"api.spotify.com"}}
	e.wire.hook = e.disconnect
	if err := e.scan(nil); err != nil {
		t.Errorf("Work = %v, want nil and no snooze", err)
	}
	if e.hasSnapshot(e.u, e.loc) {
		t.Error("the quota wait wrote a row for a disconnected account")
	}
}

// reasonsThen disconnects when the digest asks for reason lines, which is
// after it has read the list and before it sends.
type reasonsThen struct {
	ReasonSource
	then func()
}

func (r reasonsThen) ReasonsFor(ctx context.Context, u uuid.UUID) (map[string]string, error) {
	out, err := r.ReasonSource.ReasonsFor(ctx, u)
	r.then()
	return out, err
}

func TestDisconnectBeforeTheDigestIsSent(t *testing.T) {
	e := newDisconnectEnv(t, true)
	if err := e.scan(nil); err != nil {
		t.Fatal(err)
	}
	if mail := e.digest(reasonsThen{e.aff, e.disconnect}); len(mail) != 0 {
		t.Errorf("sent after the disconnect: %v", mail)
	}
	if n := e.count(`SELECT count(*) FROM user_digest_sent`); n != 0 {
		t.Errorf("%d shows recorded as sent", n)
	}
}

// A token refresh under way does not write the rotated credential back, and
// the access token it got is neither returned nor cached.
func TestDisconnectDuringATokenRefresh(t *testing.T) {
	e := newDisconnectEnv(t, false)
	requests := 0
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		e.disconnect()
		return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"access_token":"at","token_type":"Bearer","expires_in":3600,"refresh_token":"rotated"}`))}, nil
	})}
	tokens := &auth.TokenService{Pool: e.pool, EncKey: e.key, ClientID: "test", HTTPClient: hc}
	for range 2 {
		if tok, err := tokens.AccessTokenFor(e.ctx, e.u); !errors.Is(err, auth.ErrSpotifyDisconnected) || tok != "" {
			t.Errorf("AccessTokenFor = %q, %v; want ErrSpotifyDisconnected", tok, err)
		}
	}
	if requests != 1 {
		t.Errorf("token requests = %d, want 1", requests)
	}
	u, err := db.GetUserByID(e.ctx, e.pool, e.u)
	if err != nil || u.HasSpotifyCredential() {
		t.Errorf("reconnected behind the person's back (%v)", err)
	}
}
