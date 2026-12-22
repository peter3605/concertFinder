package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/push"
	"github.com/peterho/concertfinder/internal/testdb"
)

// On-sale reminders (CF-B44b), driven through the real writer, sweep, send and
// queries, on an injected clock.

var saleFallback = FallbackLocation{Latitude: 40.7128, Longitude: -74.006, RadiusMiles: 50}

type saleEnv struct {
	*noticeEnv
	lead time.Duration
}

func newSaleEnv(t *testing.T) *saleEnv {
	e := newNoticeEnv(t)
	e.now = time.Date(2027, 1, 7, 16, 0, 0, 0, time.UTC)
	return &saleEnv{noticeEnv: e, lead: 24 * time.Hour}
}

type saleShow struct {
	artist, day, venue, status string
	onSaleIn                   time.Duration // from e.now; 0 means unknown
	startsIn                   time.Duration // 0 means 60 days
	asOfIn                     time.Duration
	eventID                    string // empty means one of the artist's own
}

// listing stores a show as a scan does.
func (e *saleEnv) listing(o saleShow) concerts.Concert {
	e.t.Helper()
	if o.venue == "" {
		o.venue = "The Room"
	}
	if o.day == "" {
		o.day = "2027-03-04"
	}
	if o.startsIn == 0 {
		o.startsIn = 60 * 24 * time.Hour
	}
	c := concerts.Concert{
		Artist: concerts.ArtistRef{Name: o.artist}, Date: e.now.Add(o.startsIn), LocalDate: o.day,
		Venue: o.venue, City: "Portland", State: "OR", Status: o.status,
		Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://tm.example/event-page"}},
		AsOf:  e.now.Add(o.asOfIn - time.Hour), EventIDs: []string{"ev-" + o.artist},
	}
	if o.eventID != "" {
		c.EventIDs = []string{o.eventID}
	}
	if o.onSaleIn != 0 {
		c.Sales = &concerts.Sales{PublicStart: e.now.Add(o.onSaleIn), Timezone: "America/New_York"}
	}
	c.DedupKey = concerts.DedupKey(o.artist, c.LocalDay(), c.Venue, c.City)
	row, err := concerts.RowOf(c)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := db.UpsertConcerts(e.ctx, e.pool, []db.ConcertRow{row}); err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *saleEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *saleEnv) alert(u uuid.UUID, artistID string) {
	e.t.Helper()
	e.exec(`INSERT INTO user_subscribed_artists (user_id, spotify_artist_id, display_name) VALUES ($1, $2, $2)`, u, artistID)
}

// snapshot puts shows in a person's feed at a place, each under an artist ID.
func (e *saleEnv) snapshot(u uuid.UUID, locationKey string, refs map[string]concerts.Concert) {
	e.t.Helper()
	var keys []string
	out := map[string]map[string]string{}
	for id, c := range refs {
		keys = append(keys, c.DedupKey)
		out[c.DedupKey] = map[string]string{"id": id, "name": c.Artist.Name}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := db.UpsertConcertSnapshot(e.ctx, e.pool, db.ConcertSnapshot{
		UserID: u, LocationKey: locationKey, DedupKeys: keys, ArtistRefs: raw, ComputedAt: e.now, Complete: true,
	}); err != nil {
		e.t.Fatal(err)
	}
}

func homeKey() string {
	return LocationKey(concerts.Location{Latitude: saleFallback.Latitude, Longitude: saleFallback.Longitude, RadiusMiles: saleFallback.RadiusMiles})
}

type saleQueue struct {
	worker *SendOnSaleReminderWorker
	hold   bool // queue without running, as a restart before the job ran would
	queued []SendOnSaleReminderArgs
	errs   []error
}

func (q *saleQueue) Insert(ctx context.Context, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	a, ok := args.(SendOnSaleReminderArgs)
	if !ok {
		return &rivertype.JobInsertResult{}, nil // a status notice, not this test's
	}
	q.queued = append(q.queued, a)
	if !q.hold {
		q.errs = append(q.errs, q.run(ctx, a))
	}
	return &rivertype.JobInsertResult{}, nil
}

func (q *saleQueue) run(ctx context.Context, a SendOnSaleReminderArgs) error {
	return q.worker.Work(ctx, &river.Job[SendOnSaleReminderArgs]{JobRow: &rivertype.JobRow{}, Args: a})
}

// workers builds a fresh sweep and send, as a process that just started would.
func (e *saleEnv) workers() (*SweepShowNoticesWorker, *saleQueue) {
	clock := func() time.Time { return e.now }
	q := &saleQueue{worker: &SendOnSaleReminderWorker{
		Pool: e.pool, Sender: e.mail, Push: e.apns, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }, Now: clock, Lead: e.lead, Fallback: saleFallback,
	}}
	return &SweepShowNoticesWorker{Pool: e.pool, Client: q, Now: clock, OnSaleLead: e.lead, Fallback: saleFallback}, q
}

func (e *saleEnv) run(w *SweepShowNoticesWorker) {
	e.t.Helper()
	if err := w.Work(e.ctx, &river.Job[SweepShowNoticesArgs]{JobRow: &rivertype.JobRow{}}); err != nil {
		e.t.Fatalf("sweep: %v", err)
	}
}

func (e *saleEnv) remind() *saleQueue {
	e.t.Helper()
	w, q := e.workers()
	e.run(w)
	return q
}

// mailTo is the text of every email to one person.
func (e *saleEnv) mailTo(u uuid.UUID) []string {
	var out []string
	for _, m := range e.mail.msgs {
		if m.To == "n-"+u.String()+"@example.test" {
			out = append(out, m.Subject+"\n"+m.Text)
		}
	}
	return out
}

func TestOnSaleReminderSettingOffAsksNothing(t *testing.T) {
	// No pool: any question to the database would panic.
	sweep := &SweepShowNoticesWorker{}
	if err := sweep.sweepOnSale(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	send := &SendOnSaleReminderWorker{}
	if err := send.Work(context.Background(), &river.Job[SendOnSaleReminderArgs]{
		JobRow: &rivertype.JobRow{}, Args: SendOnSaleReminderArgs{UserID: uuid.New(), Channel: "email"},
	}); err != nil {
		t.Fatal(err)
	}

	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	e.save(u, e.listing(saleShow{artist: "Off", onSaleIn: time.Hour}), time.Hour)
	e.lead = 0
	if q := e.remind(); len(q.queued) != 0 || len(e.mail.msgs) != 0 {
		t.Errorf("off, yet queued %d and mailed %d", len(q.queued), len(e.mail.msgs))
	}
}

func TestOnSaleReminderGoesToSaversByTheirSwitches(t *testing.T) {
	e := newSaleEnv(t)
	both := e.user(userOpts{instant: true, push: true})
	e.device(both, "tok-both")
	off := e.user(userOpts{digest: true})
	e.device(off, "tok-off")
	noAddress := e.user(userOpts{instant: true})
	e.exec(`UPDATE users SET email = NULL WHERE id = $1`, noAddress)
	c := e.listing(saleShow{artist: "Saved", onSaleIn: 23 * time.Hour})
	for _, u := range []uuid.UUID{both, off, noAddress} {
		e.save(u, c, time.Hour)
	}
	q := e.remind()
	if len(q.queued) != 2 || len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 {
		t.Fatalf("queued %+v, %d emails, %d pushes; want one each, to one person", q.queued, len(e.mail.msgs), len(e.apns.sent))
	}
	m := e.mail.msgs[0]
	// e.now + 23h is Jan 8, 15:00 UTC.
	if m.Subject != "On sale Fri, Jan 8: Saved" || !strings.Contains(m.Text, "Tickets go on sale Fri, Jan 8, 10:00 AM EST") || m.UnsubscribeURL == "" {
		t.Errorf("email = %q\n%s", m.Subject, m.Text)
	}
	p := e.apns.sent[0].Payload
	if p.APS.Alert.Title != "On sale soon" || p.APS.Alert.Body != "Saved at The Room: Fri, Jan 8, 10:00 AM EST" {
		t.Errorf("push = %q / %q", p.APS.Alert.Title, p.APS.Alert.Body)
	}
	if p.DedupKey != c.DedupKey || p.EventKey == "" || p.Artist != "Saved" || p.Venue != "The Room" || p.EventDate != "2027-03-04" {
		t.Errorf("payload = %+v", p)
	}
	e.remind()
	if len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 || e.ledger(both, db.ChannelEmail) != 1 || e.ledger(both, db.ChannelPush) != 1 {
		t.Errorf("a repeat sweep sent again: %d emails, %d pushes", len(e.mail.msgs), len(e.apns.sent))
	}
}

func TestOnSaleReminderGoesToAlertHoldersInCurrentPlacesOnly(t *testing.T) {
	e := newSaleEnv(t)
	alerted := e.listing(saleShow{artist: "Alerted", onSaleIn: time.Hour})
	other := e.listing(saleShow{artist: "Unalerted", venue: "Other", onSaleIn: time.Hour})
	away := e.listing(saleShow{artist: "Away", venue: "Far", onSaleIn: time.Hour})

	// Home is the server's default for someone who saved no location.
	holder := e.user(userOpts{instant: true})
	e.alert(holder, "tm:A")
	e.snapshot(holder, homeKey(), map[string]concerts.Concert{"tm:A": alerted, "tm:U": other})

	// Has the show in the feed, with no save and no alert for it.
	bystander := e.user(userOpts{instant: true})
	e.alert(bystander, "tm:Z")
	e.snapshot(bystander, homeKey(), map[string]concerts.Concert{"tm:A": alerted})

	// Has the alert, but the show is only in another person's feed.
	noFeed := e.user(userOpts{instant: true})
	e.alert(noFeed, "tm:A")

	// Moved: the snapshot of the place they left is still there, and so is the
	// default place's, which is not theirs once they saved a location.
	mover := e.user(userOpts{instant: true})
	e.alert(mover, "tm:W")
	e.exec(`INSERT INTO user_locations (user_id, latitude, longitude, radius_miles) VALUES ($1, 45.5, -122.6, 25)`, mover)
	e.snapshot(mover, "34.0000,-118.0000,25", map[string]concerts.Concert{"tm:W": away})
	e.snapshot(mover, homeKey(), map[string]concerts.Concert{"tm:W": away})

	// A second city, on an account without Spotify, and on one with it.
	city := concerts.Location{Latitude: 47.6, Longitude: -122.3, RadiusMiles: 30}
	traveller := e.user(userOpts{instant: true})
	e.exec(`UPDATE users SET spotify_user_id = NULL WHERE id = $1`, traveller)
	spotify := e.user(userOpts{instant: true})
	for _, u := range []uuid.UUID{traveller, spotify} {
		e.alert(u, "tm:W")
		e.exec(`INSERT INTO user_locations (user_id, latitude, longitude, radius_miles) VALUES ($1, 45.5, -122.6, 25)`, u)
		e.exec(`INSERT INTO user_cities (user_id, latitude, longitude, radius_miles, label) VALUES ($1, $2, $3, $4, 'Seattle')`,
			u, city.Latitude, city.Longitude, city.RadiusMiles)
		e.snapshot(u, LocationKey(city), map[string]concerts.Concert{"tm:W": away})
	}

	e.remind()
	for name, tc := range map[string]struct {
		u    uuid.UUID
		want int
	}{"holder": {holder, 1}, "bystander": {bystander, 0}, "no feed": {noFeed, 0}, "mover": {mover, 0},
		"second city": {traveller, 1}, "a Spotify account's city": {spotify, 0}} {
		if got := e.mailTo(tc.u); len(got) != tc.want {
			t.Errorf("%s: %d emails, want %d", name, len(got), tc.want)
		}
	}
	// Each reminder carries only that person's shows.
	if got := e.mailTo(holder); len(got) == 1 && (!strings.Contains(got[0], "Alerted") || strings.Contains(got[0], "Unalerted") || strings.Contains(got[0], "Away")) {
		t.Errorf("holder's email:\n%s", got[0])
	}
	if got := e.mailTo(traveller); len(got) == 1 && (!strings.Contains(got[0], "Away") || strings.Contains(got[0], "Alerted")) {
		t.Errorf("traveller's email:\n%s", got[0])
	}
}

func TestOneOnSaleReminderPerNightAndSeveralNightsInOneMessage(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true, push: true})
	e.device(u, "tok")
	a := e.listing(saleShow{artist: "First", onSaleIn: 2 * time.Hour})
	e.save(u, a, time.Hour)
	e.alert(u, "tm:A")
	e.snapshot(u, homeKey(), map[string]concerts.Concert{"tm:A": a}) // saved and alerted
	other := e.listing(saleShow{artist: "Elsewhere", venue: "Hall", onSaleIn: 3 * time.Hour})
	e.save(u, other, time.Hour)
	e.remind()
	if len(e.mail.msgs) != 1 || e.mail.msgs[0].Subject != "2 shows go on sale soon" {
		t.Fatalf("emails = %+v", e.mail.msgs)
	}
	if len(e.apns.sent) != 1 || e.apns.sent[0].Payload.APS.Alert.Title != "2 shows go on sale soon" ||
		e.apns.sent[0].Payload.APS.Alert.Body != "First, Elsewhere" {
		t.Fatalf("pushes = %+v", e.apns.sent)
	}
	// The second act of the first night turns up later.
	b := e.listing(saleShow{artist: "Second", onSaleIn: 2 * time.Hour})
	e.save(u, b, time.Hour)
	e.remind()
	if len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 {
		t.Errorf("a second act gave another reminder: %d emails, %d pushes", len(e.mail.msgs), len(e.apns.sent))
	}

	// Two acts of one bill owed together are one entry and one message.
	v := e.user(userOpts{instant: true, push: true})
	e.device(v, "tok-v")
	e.save(v, a, time.Hour)
	e.save(v, b, time.Hour)
	e.remind()
	got := e.mailTo(v)
	if len(got) != 1 || !strings.HasPrefix(got[0], "On sale Thu, Jan 7: ") || !strings.Contains(got[0], "First") || !strings.Contains(got[0], "Second") {
		t.Errorf("bill email = %q", got)
	}
	if len(e.apns.sent) != 2 || e.apns.sent[1].Payload.APS.Alert.Title != "On sale soon" {
		t.Errorf("pushes = %+v", e.apns.sent)
	}
}

func TestOnSaleReminderOnlyForWhatIsStillAheadAndOn(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true, push: true})
	e.device(u, "tok")
	save := func(o saleShow) concerts.Concert {
		o.venue = o.artist
		c := e.listing(o)
		e.save(u, c, time.Hour)
		return c
	}
	save(saleShow{artist: "Too early", onSaleIn: e.lead + time.Second})
	save(saleShow{artist: "Just started", onSaleIn: -time.Second})
	save(saleShow{artist: "Unknown"})
	save(saleShow{artist: "Canceled", onSaleIn: time.Hour, status: concerts.StatusCanceled})
	save(saleShow{artist: "Postponed", onSaleIn: time.Hour, status: concerts.StatusPostponed})
	save(saleShow{artist: "Played", onSaleIn: time.Hour, startsIn: -time.Minute})
	replaced := save(saleShow{artist: "Replaced", onSaleIn: time.Hour})
	e.exec(`UPDATE concerts SET superseded_by = 'elsewhere' WHERE dedup_key = $1`, replaced.DedupKey)
	// The column and the body disagree, as after a rollback and a new deploy.
	stale := save(saleShow{artist: "Disagrees", onSaleIn: time.Hour})
	e.exec(`UPDATE concerts SET data = jsonb_set(data, '{sales,public_start}', '"2027-02-01T15:00:00Z"') WHERE dedup_key = $1`, stale.DedupKey)
	gone := save(saleShow{artist: "No body", onSaleIn: time.Hour})
	e.exec(`UPDATE concerts SET data = data - 'sales' WHERE dedup_key = $1`, gone.DedupKey)

	if q := e.remind(); len(q.queued) != 0 {
		t.Fatalf("queued %+v, emails %+v", q.queued, e.mail.msgs)
	}
	// Exactly the lead time away is inside it, and a rescheduled show counts.
	save(saleShow{artist: "Edge", onSaleIn: e.lead, status: concerts.StatusRescheduled})
	e.remind()
	if len(e.mail.msgs) != 1 || !strings.HasSuffix(e.mail.msgs[0].Subject, ": Edge") {
		t.Errorf("emails = %+v", e.mail.msgs)
	}
}

func TestOnSaleTimeThatMoves(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	e.save(u, e.listing(saleShow{artist: "Mover", onSaleIn: 2 * time.Hour}), time.Hour)
	// Moved three days later before anything was sent.
	e.listing(saleShow{artist: "Mover", onSaleIn: 74 * time.Hour, asOfIn: time.Minute})
	e.remind()
	if len(e.mail.msgs) != 0 {
		t.Fatalf("reminded at the old time: %+v", e.mail.msgs)
	}
	start := e.now
	e.now = start.Add(51 * time.Hour)
	e.remind()
	if len(e.mail.msgs) != 1 || !strings.Contains(e.mail.msgs[0].Text, "Sun, Jan 10, 1:00 PM EST") {
		t.Fatalf("emails at the new time = %+v", e.mail.msgs)
	}
	// Moved again after sending: no second one.
	e.now = start
	e.listing(saleShow{artist: "Mover", onSaleIn: 120 * time.Hour, asOfIn: 2 * time.Minute})
	e.now = start.Add(100 * time.Hour)
	e.remind()
	if len(e.mail.msgs) != 1 {
		t.Errorf("%d emails after the time moved again", len(e.mail.msgs))
	}
}

func TestMovedShowGetsNoSecondOnSaleReminder(t *testing.T) {
	e := newSaleEnv(t)
	saver := e.user(userOpts{instant: true, push: true})
	e.device(saver, "tok-s")
	holder := e.user(userOpts{instant: true, push: true})
	e.device(holder, "tok-h")
	old := e.listing(saleShow{artist: "Shifty", onSaleIn: 2 * time.Hour})
	// Another act of the same night, which this holder was not reminded about.
	second := e.listing(saleShow{artist: "Support", onSaleIn: 2 * time.Hour})
	e.save(saver, old, time.Hour)
	e.alert(holder, "tm:S")
	e.snapshot(holder, homeKey(), map[string]concerts.Concert{"tm:S": old})
	e.remind()
	if len(e.mail.msgs) != 2 || len(e.apns.sent) != 2 {
		t.Fatalf("%d emails, %d pushes before the move", len(e.mail.msgs), len(e.apns.sent))
	}

	moved := e.listing(saleShow{artist: "Shifty", day: "2027-04-09", onSaleIn: 3 * time.Hour})
	movedSecond := e.listing(saleShow{artist: "Support", day: "2027-04-09", onSaleIn: 3 * time.Hour})
	for _, m := range [][2]concerts.Concert{{old, moved}, {second, movedSecond}} {
		if err := db.MoveSaves(e.ctx, e.pool, m[0].DedupKey, m[1].DedupKey, m[0].LocalDate, e.now); err != nil {
			t.Fatal(err)
		}
	}
	e.alert(holder, "tm:O")
	e.snapshot(holder, homeKey(), map[string]concerts.Concert{"tm:S": moved, "tm:O": movedSecond})
	if q := e.remind(); len(q.queued) != 0 {
		t.Errorf("a moved show was reminded again: %+v", q.queued)
	}
}

func TestOnSaleReminderSurvivesARestartAndAFailedSend(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true, push: true})
	e.device(u, "tok")
	e.save(u, e.listing(saleShow{artist: "Retry", onSaleIn: 5 * time.Hour}), time.Hour)

	// Queued, then the process restarts before the jobs run.
	w, lost := e.workers()
	lost.hold = true
	e.run(w)
	if len(lost.queued) != 2 || len(e.mail.msgs) != 0 {
		t.Fatalf("queued %+v", lost.queued)
	}
	e.mail.fail = 1
	e.apns.errs["tok"] = errors.New("connection reset")
	q := e.remind()
	if len(q.errs) != 2 || q.errs[0] == nil || q.errs[1] == nil {
		t.Fatalf("failed sends reported %v", q.errs)
	}
	if e.ledger(u, db.ChannelEmail) != 0 || e.ledger(u, db.ChannelPush) != 0 {
		t.Fatal("a failed send was recorded")
	}
	delete(e.apns.errs, "tok")
	e.apns.sent = nil
	e.remind()
	// The jobs from before the restart run late: nothing is owed any more.
	for _, a := range lost.queued {
		if err := lost.run(e.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	e.remind()
	if len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 {
		t.Errorf("%d emails, %d pushes, want exactly one each", len(e.mail.msgs), len(e.apns.sent))
	}
}

func TestFailedOnSaleSendIsDroppedOnceTheSaleHasStarted(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{instant: true})
	e.save(u, e.listing(saleShow{artist: "Late", onSaleIn: time.Hour}), time.Hour)
	e.mail.fail = 1
	q := e.remind()
	if len(q.errs) != 1 || q.errs[0] == nil {
		t.Fatalf("errs = %v", q.errs)
	}
	e.now = e.now.Add(time.Hour + time.Second)
	_, retry := e.workers()
	if err := retry.run(e.ctx, q.queued[0]); err != nil {
		t.Fatal(err)
	}
	if later := e.remind(); len(later.queued) != 0 || len(e.mail.msgs) != 0 {
		t.Errorf("sent after the on-sale: %+v", e.mail.msgs)
	}
}

// A dead token is retired and counts as handled.
func TestOnSalePushWithADeadToken(t *testing.T) {
	e := newSaleEnv(t)
	u := e.user(userOpts{push: true})
	e.device(u, "dead")
	e.apns.errs["dead"] = &push.Error{StatusCode: 410, Reason: "Unregistered"}
	e.save(u, e.listing(saleShow{artist: "Gone", onSaleIn: time.Hour}), time.Hour)
	q := e.remind()
	if len(q.errs) != 1 || q.errs[0] != nil || e.ledger(u, db.ChannelPush) != 1 {
		t.Errorf("errs = %v, ledger = %d", q.errs, e.ledger(u, db.ChannelPush))
	}
}

func TestOnSaleSendsAreUniquePerPersonAndChannel(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	args := SendOnSaleReminderArgs{UserID: uuid.New(), Channel: "email"}
	if first, err := rc.Insert(ctx, args, nil); err != nil || first.UniqueSkippedAsDuplicate {
		t.Fatalf("first insert: %+v %v", first, err)
	}
	if second, err := rc.Insert(ctx, args, nil); err != nil || !second.UniqueSkippedAsDuplicate {
		t.Errorf("second insert was not collapsed: %+v %v", second, err)
	}
	status, err := rc.Insert(ctx, SendShowNoticeArgs{UserID: args.UserID, Channel: "email"}, nil)
	if err != nil || status.UniqueSkippedAsDuplicate {
		t.Errorf("a status notice was collapsed with it: %+v %v", status, err)
	}
}
